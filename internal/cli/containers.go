package cli

import (
	"fmt"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var containersCmd = &cobra.Command{
	Use:   "containers",
	Short: "List running containers for the application",
	Long: `List all running Docker containers associated with the application.
This is useful to discover container names for use with 'mushak logs --container'.`,
	RunE: withTimer(runContainers),
}

func init() {
	rootCmd.AddCommand(containersCmd)
}

func runContainers(cmd *cobra.Command, args []string) error {
	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Containers")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	println()

	// Connect SSH
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	// List running containers belonging to this app (app + static infra)
	appPattern := fmt.Sprintf("^mushak-%s-|^%s_", cfg.AppName, cfg.AppName)
	dockerCmd := fmt.Sprintf(
		"docker ps --format '{{.Names}}\t{{.Status}}\t{{.Ports}}' | grep -E '%s' || true",
		appPattern,
	)

	result, err := executor.Run(dockerCmd)
	if err != nil {
		return fmt.Errorf("failed to list containers: %w", err)
	}

	result = strings.TrimSpace(result)
	if result == "" {
		ui.PrintWarning("No running containers found")
		return nil
	}

	fmt.Printf("%-30s %s\n", "NAMES", "STATUS / PORTS")
	fmt.Println(result)

	return nil
}
