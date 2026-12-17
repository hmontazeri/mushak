package cli

import (
	"fmt"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var redeployCmd = &cobra.Command{
	Use:   "redeploy",
	Short: "Trigger a redeployment on server",
	Long: `Trigger a redeployment of the current version on the server.
This is useful if you want to restart the application or apply environment changes
without pushing new code.`,
	RunE: withTimer(runRedeploy),
}

func init() {
	rootCmd.AddCommand(redeployCmd)
}

func runRedeploy(cmd *cobra.Command, args []string) error {
	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Redeploy")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	println()

	// Connect SSH
	ui.PrintInfo("Connecting to server...")
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()
	ui.PrintSuccess("Connected to server")

	// Load application configuration
	appCfg, err := config.LoadConfig("mushak.yaml")
	if err != nil {
		return fmt.Errorf("invalid mushak.yaml: %w", err)
	}

	// Update post-receive hook on server to ensure it has the latest logic/config
	if err := installHook(executor, cfg, appCfg, false); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to update deployment hook: %v", err))
	}

	// Trigger Redeploy
	if err := server.TriggerRedeploy(executor, cfg); err != nil {
		return err
	}

	return nil
}
