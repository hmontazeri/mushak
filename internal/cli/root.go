package cli

import (
	"github.com/fatih/color"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var (
	globalYes     bool
	globalNoColor bool
	globalNoInput bool
	globalQuiet   bool
)

var rootCmd = &cobra.Command{
	Use:   "mushak",
	Short: "Zero-config, zero-downtime deployments to Linux servers",
	Long: `Mushak is a CLI tool that enables PaaS-like deployments to your own Linux server.
It uses Git push deployments with automatic Docker builds, health checks, and zero-downtime
switching via Caddy reverse proxy.`,
}

// Execute runs the root command
func Execute() error {
	return rootCmd.Execute()
}

var checkUpdateFunc func()

func init() {
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		if globalNoColor {
			color.NoColor = true
		}
		ui.SetQuiet(globalQuiet)
		// Don't check updates for completion, help, or upgrade commands
		if cmd.Name() == "completion" || cmd.Name() == "help" || cmd.Name() == "upgrade" || cmd.Name() == "update" {
			return
		}
		checkUpdateFunc = CheckUpdateAsync()
	}

	rootCmd.PersistentPostRun = func(cmd *cobra.Command, args []string) {
		if checkUpdateFunc != nil {
			checkUpdateFunc()
		}
	}

	rootCmd.PersistentFlags().BoolVarP(&globalYes, "yes", "y", false, "Automatically answer yes to confirmation prompts (non-interactive)")
	rootCmd.PersistentFlags().BoolVar(&globalNoColor, "no-color", false, "Disable colored output")
	rootCmd.PersistentFlags().BoolVar(&globalNoInput, "no-input", false, "Disable interactive prompts (requires flags/SHA arguments or --yes)")
	rootCmd.PersistentFlags().BoolVarP(&globalQuiet, "quiet", "q", false, "Suppress non-essential progress output")
}
