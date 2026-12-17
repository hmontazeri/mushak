package cli

import (
	"fmt"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var rollbackCmd = &cobra.Command{
	Use:   "rollback [sha]",
	Short: "Rollback to a previous deployment",
	Long: `Rollback to a previous deployment version.

Without arguments, lists available versions for rollback.
With a SHA argument, rolls back to that specific version.

Examples:
  mushak rollback          # List available versions
  mushak rollback abc123d  # Rollback to specific version
  mushak rollback -1       # Rollback to previous version`,
	RunE: withTimer(runRollback),
}

func init() {
	rootCmd.AddCommand(rollbackCmd)
}

func runRollback(cmd *cobra.Command, args []string) error {
	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Rollback")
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
	println()

	// List available versions
	ui.PrintInfo("Fetching available versions...")
	versions, err := server.ListVersions(executor, cfg.AppName)
	if err != nil {
		return fmt.Errorf("failed to list versions: %w", err)
	}

	if len(versions) == 0 {
		ui.PrintWarning("No previous versions available for rollback.")
		ui.PrintInfo("Deploy at least once to enable rollback functionality.")
		return nil
	}

	// If no argument, show list and prompt for selection
	if len(args) == 0 {
		if globalNoInput || !isInteractive() {
			return fmt.Errorf("no SHA specified; pass a SHA argument or run interactively (e.g. 'mushak rollback <sha>')")
		}
		return showVersionsAndPrompt(executor, cfg, versions)
	}

	// Handle -1 for "previous version"
	targetSHA := args[0]
	if targetSHA == "-1" {
		// Find the first non-current version
		for _, v := range versions {
			if !v.IsCurrent {
				targetSHA = v.SHA
				break
			}
		}
		if targetSHA == "-1" {
			return fmt.Errorf("no previous version available to rollback to")
		}
	}

	// Verify target exists
	var targetVersion *server.DeploymentVersion
	for i, v := range versions {
		if strings.HasPrefix(v.SHA, targetSHA) {
			targetVersion = &versions[i]
			break
		}
	}

	if targetVersion == nil {
		return fmt.Errorf("version %s not found or image not available", targetSHA)
	}

	if targetVersion.IsCurrent {
		ui.PrintWarning(fmt.Sprintf("Version %s is already the current deployment.", targetSHA))
		return nil
	}

	// Execute rollback
	return server.ExecuteRollback(executor, cfg, targetVersion.SHA)
}

func showVersionsAndPrompt(executor *ssh.Executor, cfg *config.DeployConfig, versions []server.DeploymentVersion) error {
	println()
	ui.PrintInfo("Available versions for rollback:")

	items := make([]string, 0, len(versions)+1)
	for _, v := range versions {
		method := v.Method
		if method == "" {
			method = "-"
		}
		subject := v.Subject
		if subject == "" {
			subject = "(no commit subject)"
		}
		current := ""
		if v.IsCurrent {
			current = "  [current]"
		}
		items = append(items, fmt.Sprintf("%-10s  %-19s  %-8s  %s%s",
			v.SHA, formatTimestamp(v.Timestamp), method, truncateText(subject, 60), current))
	}
	items = append(items, "Cancel")

	idx, err := utils.Select("Select a version to roll back to", items, 12)
	if err != nil {
		return err
	}
	if idx < 0 || idx >= len(versions) {
		ui.PrintInfo("Rollback cancelled.")
		return nil
	}

	targetVersion := versions[idx]
	if targetVersion.IsCurrent {
		ui.PrintWarning(fmt.Sprintf("Version %s is already the current deployment.", targetVersion.SHA))
		return nil
	}

	confirmMsg := fmt.Sprintf("Rollback to version %s?", targetVersion.SHA)
	if targetVersion.Subject != "" {
		confirmMsg = fmt.Sprintf("Rollback to version %s (%s)?", targetVersion.SHA, truncateText(targetVersion.Subject, 50))
	}
	confirm, err := confirmPrompt(confirmMsg)
	if err != nil {
		return err
	}

	if !confirm {
		ui.PrintInfo("Rollback cancelled.")
		return nil
	}

	println()
	return server.ExecuteRollback(executor, cfg, targetVersion.SHA)
}
