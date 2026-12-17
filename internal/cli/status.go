package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var statusJSON bool

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show deployment and server status",
	Long: `Status shows the current deployment information for the app:
- deployed commit and last deployment time
- running containers (app and persistent infrastructure)
- environment file and Caddy status
- domain configuration

Use --json for machine-readable output.`,
	RunE: runStatus,
}

func init() {
	rootCmd.AddCommand(statusCmd)
	statusCmd.Flags().BoolVar(&statusJSON, "json", false, "Output status as JSON")
}

type statusContainer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Ports  string `json:"ports,omitempty"`
}

type statusLastDeploy struct {
	SHA       string `json:"sha,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
	Port      string `json:"port,omitempty"`
	Method    string `json:"method,omitempty"`
}

type statusInfo struct {
	App         string            `json:"app"`
	Server      string            `json:"server"`
	Domain      string            `json:"domain"`
	URL         string            `json:"url"`
	Branch      string            `json:"branch"`
	DeployedSHA string            `json:"deployed_sha,omitempty"`
	LastDeploy  statusLastDeploy  `json:"last_deploy"`
	Containers  []statusContainer `json:"containers"`
	EnvFile     string            `json:"env_file,omitempty"`
	CaddyActive string            `json:"caddy_active"`
	CaddyDomain string            `json:"caddy_domain,omitempty"`
}

func runStatus(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	script := fmt.Sprintf(`
APP=%s
echo "CURRENT_SHA=$(if [ -L /var/www/$APP/current ]; then readlink -f /var/www/$APP/current | xargs -r basename; fi)"
echo "MANIFEST_LAST=$(tail -n 1 /var/www/$APP/.deployments 2>/dev/null || true)"
if [ -f /var/www/$APP/.env.prod ]; then echo "ENV_FILE=.env.prod"; elif [ -f /var/www/$APP/.env ]; then echo "ENV_FILE=.env"; else echo "ENV_FILE="; fi
echo "CADDY_ACTIVE=$(systemctl is-active caddy 2>/dev/null || true)"
echo "CADDY_DOMAIN=$(grep -m1 -E '^[^#[:space:]].*\{' /etc/caddy/apps/$APP.caddy 2>/dev/null | sed 's/[[:space:]]*{.*//')"
echo "CONTAINERS_BEGIN"
docker ps --format '{{.Names}}|{{.Status}}|{{.Ports}}' 2>/dev/null | grep -E "^mushak-$APP-|^${APP}_" || true
echo "CONTAINERS_END"
`, cfg.AppName)

	out, err := executor.Run(script)
	if err != nil {
		return fmt.Errorf("failed to query status: %w", err)
	}

	info := statusInfo{
		App:        cfg.AppName,
		Server:     fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
		Domain:     cfg.Domain,
		URL:        fmt.Sprintf("https://%s", cfg.Domain),
		Branch:     cfg.Branch,
		Containers: []statusContainer{},
	}

	inContainers := false
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		switch {
		case line == "CONTAINERS_BEGIN":
			inContainers = true
			continue
		case line == "CONTAINERS_END":
			inContainers = false
			continue
		case inContainers:
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.SplitN(line, "|", 3)
			if len(parts) < 2 {
				continue
			}
			container := statusContainer{Name: parts[0], Status: parts[1]}
			if len(parts) == 3 {
				container.Ports = parts[2]
			}
			info.Containers = append(info.Containers, container)
		default:
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch key {
			case "CURRENT_SHA":
				info.DeployedSHA = strings.TrimSpace(val)
			case "MANIFEST_LAST":
				fields := strings.Fields(val)
				if len(fields) >= 2 {
					info.LastDeploy.SHA = fields[0]
					info.LastDeploy.Timestamp = fields[1]
				}
				if len(fields) >= 3 {
					info.LastDeploy.Port = fields[2]
				}
				if len(fields) >= 4 {
					info.LastDeploy.Method = fields[3]
				}
			case "ENV_FILE":
				info.EnvFile = strings.TrimSpace(val)
			case "CADDY_ACTIVE":
				info.CaddyActive = strings.TrimSpace(val)
			case "CADDY_DOMAIN":
				info.CaddyDomain = strings.TrimSpace(val)
			}
		}
	}

	if statusJSON {
		encoded, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	ui.PrintHeader("Mushak Status")
	ui.PrintKeyValue("App", info.App)
	ui.PrintKeyValue("Server", info.Server)
	ui.PrintKeyValue("Domain", info.URL)
	ui.PrintKeyValue("Branch", info.Branch)

	deployed := info.DeployedSHA
	if deployed == "" {
		deployed = "not deployed yet"
	}
	ui.PrintKeyValue("Deployed commit", deployed)

	if info.LastDeploy.Timestamp != "" {
		details := formatTimestamp(info.LastDeploy.Timestamp)
		if info.LastDeploy.Method != "" {
			details += " (" + info.LastDeploy.Method
			if info.LastDeploy.Port != "" {
				details += ", port " + info.LastDeploy.Port
			}
			details += ")"
		}
		ui.PrintKeyValue("Last deployment", details)
	}

	envFile := info.EnvFile
	if envFile == "" {
		envFile = "none"
	}
	ui.PrintKeyValue("Env file", envFile)

	caddy := info.CaddyActive
	if caddy == "" {
		caddy = "unknown"
	}
	if info.CaddyDomain != "" {
		caddy += " (" + info.CaddyDomain + ")"
	}
	ui.PrintKeyValue("Caddy", caddy)

	fmt.Printf("→ Containers (%d running):\n", len(info.Containers))
	if len(info.Containers) == 0 {
		ui.PrintWarning("No running containers found for this app")
	} else {
		for _, c := range info.Containers {
			line := fmt.Sprintf("  %-40s %s", c.Name, c.Status)
			if c.Ports != "" {
				line += "  " + c.Ports
			}
			fmt.Println(line)
		}
	}

	warned := false
	if info.DeployedSHA == "" {
		ui.PrintWarning("This app has not been deployed yet. Run 'mushak deploy'.")
		warned = true
	}
	if info.CaddyActive != "" && info.CaddyActive != "active" {
		ui.PrintWarning(fmt.Sprintf("Caddy service is %s on the server", info.CaddyActive))
		warned = true
	}
	if info.CaddyDomain != "" && info.CaddyDomain != cfg.Domain {
		ui.PrintWarning(fmt.Sprintf("Configured domain (%s) differs from active Caddy domain (%s)", cfg.Domain, info.CaddyDomain))
		warned = true
	}
	if len(info.Containers) == 0 && info.DeployedSHA != "" {
		ui.PrintWarning("No containers are running. Try 'mushak redeploy' or check 'mushak logs'.")
		warned = true
	}
	if !warned {
		ui.PrintSuccess("App looks healthy")
	}
	println()
	return nil
}
