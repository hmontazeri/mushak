package cli

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var domainCmd = &cobra.Command{
	Use:   "domain [NEW_DOMAIN]",
	Short: "Update the domain name for the deployed application",
	Long: `Update the domain name for the deployed application.
This command updates:
1. The local configuration
2. The running Caddy configuration on the server (immediate effect)
3. The deployment hook on the server (for future deployments)

Note: You must ensure your DNS records point to the server.`,
	Args: cobra.ExactArgs(1),
	RunE: withTimer(runDomain),
}

var domainForce bool

func init() {
	rootCmd.AddCommand(domainCmd)
	domainCmd.Flags().BoolVarP(&domainForce, "force", "f", false, "Skip DNS confirmation")
}

func runDomain(cmd *cobra.Command, args []string) error {
	newDomain := args[0]
	if err := config.ValidateDomain(newDomain); err != nil {
		return err
	}

	// Load deployment configuration
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Updating Domain")
	ui.PrintKeyValue("App", cfg.AppName)
	ui.PrintKeyValue("Old Domain", cfg.Domain)
	ui.PrintKeyValue("New Domain", newDomain)
	println()

	// DNS preflight
	if ips, err := lookupDomainIPs(newDomain, 3*time.Second); err != nil {
		ui.PrintWarning(fmt.Sprintf("DNS for %s does not resolve yet: %v", domainHost(newDomain), err))
	} else {
		ui.PrintSuccess(fmt.Sprintf("DNS resolves: %s -> %s", domainHost(newDomain), strings.Join(ips, ", ")))
		if serverIP := net.ParseIP(cfg.Host); serverIP != nil {
			found := false
			for _, ip := range ips {
				if parsed := net.ParseIP(ip); parsed != nil && parsed.Equal(serverIP) {
					found = true
					break
				}
			}
			if !found {
				ui.PrintWarning(fmt.Sprintf("%s does not resolve to server %s (proxy/CDN or DNS not updated yet?)", domainHost(newDomain), cfg.Host))
			}
		}
	}

	// Prompt for DNS confirmation
	if !domainForce {
		ui.PrintWarning("This will immediately route traffic for " + newDomain + " to this app.")
		ui.PrintInfo("Ensure your DNS records are updated to point to this server.")
		confirmed, err := confirmPrompt("Are your DNS records updated?")
		if err != nil {
			return err
		}
		if !confirmed {
			ui.PrintInfo("Aborted. Please update your DNS records first.")
			return nil
		}
		println()
	}

	// Connect to server
	ui.PrintInfo("Connecting to server...")
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()
	ui.PrintSuccess("Connected to server")

	// Read existing Caddy config to get the current port. Before the first
	// deployment the placeholder config has no reverse_proxy block; in that
	// case skip the live Caddy update and only update local config + hook.
	caddyConfigPath := fmt.Sprintf("/etc/caddy/apps/%s.caddy", cfg.AppName)
	caddyConfig, err := executor.Run(fmt.Sprintf("cat %s", caddyConfigPath))
	if err == nil {
		port, portErr := getPortFromCaddyConfig(caddyConfig)
		if portErr != nil {
			ui.PrintInfo("No active proxy configuration yet; Caddy will be updated on first deploy")
		} else if err := server.CreateAppCaddyConfig(executor, cfg.AppName, newDomain, port); err != nil {
			return fmt.Errorf("failed to update Caddy config: %w", err)
		}
	} else {
		ui.PrintInfo("No Caddy configuration found yet; it will be created on first deploy")
	}

	// Load application configuration
	appCfg, err := config.LoadConfig("mushak.yaml")
	if err != nil {
		return fmt.Errorf("invalid mushak.yaml: %w", err)
	}

	// Update post-receive hook
	ui.PrintInfo("Updating deployment hook...")
	if err := installHook(executor, cfg, appCfg, false); err != nil {
		return fmt.Errorf("failed to install post-receive hook: %w", err)
	}

	// Update local config
	cfg.Domain = newDomain
	if err := config.SaveDeployConfig(cfg); err != nil {
		return fmt.Errorf("failed to update local config: %w", err)
	}
	ui.PrintSuccess("Local configuration updated")

	println()
	ui.PrintSuccess(fmt.Sprintf("Domain successfully changed to %s", newDomain))
	ui.PrintInfo("Make sure your DNS records are updated to point to this server.")

	return nil
}

// getPortFromCaddyConfig extracts the port number from a Caddy config block
// Expected format: reverse_proxy localhost:<PORT>
func getPortFromCaddyConfig(config string) (int, error) {
	re := regexp.MustCompile(`reverse_proxy\s+localhost:(\d+)`)
	matches := re.FindStringSubmatch(config)
	if len(matches) < 2 {
		return 0, fmt.Errorf("could not find port in Caddy config")
	}

	port, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, fmt.Errorf("invalid port number: %s", matches[1])
	}

	return port, nil
}
