package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose local and server setup issues",
	Long: `Doctor runs a series of local, DNS and server-side checks:
- local deployment config, git repository/remote, mushak.yaml and env files
- DNS resolution of the configured domain
- SSH connectivity
- Docker, Compose, Git and Caddy on the server
- deploy repository, post-receive hook, Caddy config and app containers
- server environment file and disk usage`,
	RunE: withTimer(runDoctor),
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}

type doctorReport struct {
	passed   int
	warnings int
	failed   int
}

func (d *doctorReport) ok(name, detail string) {
	d.passed++
	ui.PrintSuccess(formatCheck(name, detail))
}

func (d *doctorReport) warn(name, detail string) {
	d.warnings++
	ui.PrintWarning(formatCheck(name, detail))
}

func (d *doctorReport) fail(name, detail string) {
	d.failed++
	ui.PrintError(formatCheck(name, detail))
}

func formatCheck(name, detail string) string {
	if detail == "" {
		return name
	}
	return name + ": " + detail
}

func runDoctor(cmd *cobra.Command, args []string) error {
	report := &doctorReport{}

	ui.PrintHeader("Local checks")

	var cfg *config.DeployConfig
	var loadErr error
	cfg, loadErr = config.LoadDeployConfig()
	if loadErr != nil {
		report.fail("Configuration", "could not load .mushak/mushak.yaml – run 'mushak init'")
	} else {
		report.ok("Configuration", fmt.Sprintf("%s on %s@%s", cfg.AppName, cfg.User, cfg.Host))
		if err := config.ValidateAppName(cfg.AppName); err != nil {
			report.fail("App name", err.Error())
		} else if err := config.ValidateDomain(cfg.Domain); err != nil {
			report.fail("Domain", err.Error())
		} else if err := config.ValidateBranch(cfg.Branch); err != nil {
			report.fail("Branch", err.Error())
		} else {
			report.ok("Configuration values", fmt.Sprintf("app=%s domain=%s branch=%s", cfg.AppName, cfg.Domain, cfg.Branch))
		}
	}

	if err := exec.Command("git", "rev-parse", "--git-dir").Run(); err != nil {
		report.fail("Git repository", "current directory is not a git repository")
	} else {
		report.ok("Git repository", "found")
	}

	if cfg != nil {
		if out, err := exec.Command("git", "remote", "get-url", cfg.RemoteName).Output(); err != nil {
			report.fail("Git remote", fmt.Sprintf("remote '%s' not found", cfg.RemoteName))
		} else {
			report.ok("Git remote", fmt.Sprintf("%s -> %s", cfg.RemoteName, strings.TrimSpace(string(out))))
		}
	}

	if _, err := os.Stat("mushak.yaml"); err != nil {
		report.warn("mushak.yaml", "not found (auto-detection/defaults will be used)")
	} else if appCfg, err := config.LoadConfig("mushak.yaml"); err != nil {
		report.fail("mushak.yaml", err.Error())
	} else {
		report.ok("mushak.yaml", fmt.Sprintf("internal_port=%d health_path=%s health_timeout=%d", appCfg.InternalPort, appCfg.HealthPath, appCfg.HealthTimeout))
	}

	if localEnv, err := utils.DetectLocalEnvFile(); err != nil {
		report.warn("Local env file", "none found (.env.prod, .env.production, .env)")
	} else if count, err := utils.CountEnvVars(localEnv); err == nil {
		report.ok("Local env file", fmt.Sprintf("%s (%d variables)", localEnv, count))
	} else {
		report.fail("Local env file", err.Error())
	}

	if cfg != nil {
		ui.PrintHeader("DNS checks")
		host := domainHost(cfg.Domain)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		ips, err := net.DefaultResolver.LookupHost(ctx, host)
		cancel()
		if err != nil {
			report.fail("DNS resolution", fmt.Sprintf("%s did not resolve: %v", host, err))
		} else {
			report.ok("DNS resolution", fmt.Sprintf("%s -> %s", host, strings.Join(ips, ", ")))
			if serverIP := net.ParseIP(cfg.Host); serverIP != nil {
				found := false
				for _, ip := range ips {
					if parsed := net.ParseIP(ip); parsed != nil && parsed.Equal(serverIP) {
						found = true
						break
					}
				}
				if !found {
					report.warn("DNS target", fmt.Sprintf("%s does not resolve to server %s (proxy/CDN or wrong DNS?)", host, cfg.Host))
				}
			}
		}
	}

	if cfg == nil {
		ui.PrintHeader("Server checks")
		report.fail("SSH connection", "skipped – deployment configuration could not be loaded")
		return finishDoctor(report)
	}

	ui.PrintHeader("Server checks")
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		report.fail("SSH connection", err.Error())
		return finishDoctor(report)
	}
	defer client.Close()
	report.ok("SSH connection", fmt.Sprintf("connected to %s@%s", cfg.User, cfg.Host))

	// Docker
	dockerVersion, _ := executor.Run("docker version --format '{{.Server.Version}}' 2>/dev/null || true")
	if strings.TrimSpace(dockerVersion) == "" {
		report.fail("Docker", "not installed or daemon not running")
	} else {
		report.ok("Docker", "server "+strings.TrimSpace(dockerVersion))
	}

	composeVersion, _ := executor.Run("docker compose version --short 2>/dev/null || true")
	if strings.TrimSpace(composeVersion) == "" {
		report.warn("Docker Compose", "plugin not installed (only needed for docker-compose projects)")
	} else {
		report.ok("Docker Compose", strings.TrimSpace(composeVersion))
	}

	gitVersion, _ := executor.Run("git --version 2>/dev/null || true")
	if strings.TrimSpace(gitVersion) == "" {
		report.fail("Git (server)", "not installed")
	} else {
		report.ok("Git (server)", strings.TrimSpace(gitVersion))
	}

	caddyVersion, _ := executor.Run("caddy version 2>/dev/null | head -n 1 || true")
	if strings.TrimSpace(caddyVersion) == "" {
		report.fail("Caddy", "not installed")
	} else {
		report.ok("Caddy", strings.TrimSpace(caddyVersion))
	}

	caddyActive, _ := executor.Run("systemctl is-active caddy 2>/dev/null || true")
	caddyActive = strings.TrimSpace(caddyActive)
	if caddyActive == "active" {
		report.ok("Caddy service", "active")
	} else if caddyActive == "" {
		report.warn("Caddy service", "status unknown")
	} else {
		report.fail("Caddy service", caddyActive)
	}

	importCheck, _ := executor.Run("grep -q 'import /etc/caddy/apps/' /etc/caddy/Caddyfile 2>/dev/null && echo yes || echo no")
	if strings.TrimSpace(importCheck) == "yes" {
		report.ok("Caddy apps import", "configured in /etc/caddy/Caddyfile")
	} else {
		report.fail("Caddy apps import", "missing in /etc/caddy/Caddyfile (run 'mushak init' again or add the import line)")
	}

	repoCheck, _ := executor.Run(fmt.Sprintf("test -d /var/repo/%s.git && echo yes || echo no", cfg.AppName))
	if strings.TrimSpace(repoCheck) != "yes" {
		report.fail("Git repository (server)", fmt.Sprintf("/var/repo/%s.git not found", cfg.AppName))
	} else {
		report.ok("Git repository (server)", fmt.Sprintf("/var/repo/%s.git", cfg.AppName))
	}

	hookCheck, _ := executor.Run(fmt.Sprintf("test -x /var/repo/%s.git/hooks/post-receive && echo yes || echo no", cfg.AppName))
	if strings.TrimSpace(hookCheck) == "yes" {
		report.ok("Deployment hook", "installed and executable")
	} else {
		report.fail("Deployment hook", "missing or not executable (run 'mushak deploy' or 'mushak redeploy')")
	}

	caddyConfigCheck, _ := executor.Run(fmt.Sprintf("test -f /etc/caddy/apps/%s.caddy && echo yes || echo no", cfg.AppName))
	if strings.TrimSpace(caddyConfigCheck) == "yes" {
		report.ok("Caddy app config", fmt.Sprintf("/etc/caddy/apps/%s.caddy", cfg.AppName))
	} else {
		report.warn("Caddy app config", fmt.Sprintf("/etc/caddy/apps/%s.caddy not found (will be created on first deploy)", cfg.AppName))
	}

	current, _ := executor.Run(fmt.Sprintf("if [ -L /var/www/%s/current ]; then readlink -f /var/www/%s/current | xargs -r basename; fi", cfg.AppName, cfg.AppName))
	current = strings.TrimSpace(current)
	if current == "" {
		report.fail("Current deployment", "no deployment found (run 'mushak deploy')")
	} else {
		report.ok("Current deployment", current)
	}

	containersOut, _ := executor.Run(fmt.Sprintf("docker ps --format '{{.Names}}|{{.Status}}' 2>/dev/null | grep -E '^mushak-%s-|^%s_' || true", cfg.AppName, cfg.AppName))
	var containers []string
	unhealthy := false
	for _, line := range strings.Split(containersOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		containers = append(containers, line)
		lower := strings.ToLower(line)
		if strings.Contains(lower, "unhealthy") || strings.Contains(lower, "restarting") {
			unhealthy = true
		}
	}
	if len(containers) == 0 {
		report.fail("Containers", "no running containers for this app (try 'mushak redeploy')")
	} else if unhealthy {
		report.warn("Containers", fmt.Sprintf("%d running, at least one unhealthy/restarting", len(containers)))
	} else {
		report.ok("Containers", fmt.Sprintf("%d running", len(containers)))
	}

	envCheck, _ := executor.Run(fmt.Sprintf("if [ -f /var/www/%s/.env.prod ]; then echo .env.prod; elif [ -f /var/www/%s/.env ]; then echo .env; fi", cfg.AppName, cfg.AppName))
	envCheck = strings.TrimSpace(envCheck)
	if envCheck == "" {
		report.warn("Server env file", "none found (use 'mushak env push')")
	} else {
		report.ok("Server env file", envCheck)
	}

	diskOut, _ := executor.Run("df -P / 2>/dev/null | awk 'NR==2 {print $5}' | tr -d '%'")
	if pct, err := strconv.Atoi(strings.TrimSpace(diskOut)); err == nil {
		switch {
		case pct >= 95:
			report.fail("Disk usage", fmt.Sprintf("/ is %d%% full", pct))
		case pct >= 85:
			report.warn("Disk usage", fmt.Sprintf("/ is %d%% full", pct))
		default:
			report.ok("Disk usage", fmt.Sprintf("/ is %d%% full", pct))
		}
	}

	return finishDoctor(report)
}

func finishDoctor(report *doctorReport) error {
	println()
	if report.failed > 0 {
		ui.PrintError(fmt.Sprintf("Doctor found %d error(s) and %d warning(s) (%d passed)", report.failed, report.warnings, report.passed))
		return fmt.Errorf("%d check(s) failed", report.failed)
	}
	if report.warnings > 0 {
		ui.PrintWarning(fmt.Sprintf("Doctor finished with %d warning(s) (%d passed)", report.warnings, report.passed))
		return nil
	}
	ui.PrintSuccess(fmt.Sprintf("All %d checks passed", report.passed))
	return nil
}

func domainHost(domain string) string {
	if host, _, err := net.SplitHostPort(domain); err == nil {
		return host
	}
	return domain
}
