package cli

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var openPrintOnly bool

var openCmd = &cobra.Command{
	Use:   "open [path]",
	Short: "Open the application URL in the browser",
	Long: `Open the deployed application URL (https://<domain>) in the default browser.
An optional path is appended, e.g. 'mushak open /admin'.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runOpen,
}

func init() {
	rootCmd.AddCommand(openCmd)
	openCmd.Flags().BoolVar(&openPrintOnly, "print", false, "Only print the URL without opening a browser")
}

func runOpen(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	url := "https://" + strings.TrimSuffix(cfg.Domain, "/")
	if len(args) > 0 && args[0] != "" {
		path := strings.TrimPrefix(args[0], "/")
		url = url + "/" + path
	}

	if openPrintOnly {
		fmt.Println(url)
		return nil
	}

	var browserCmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		browserCmd = exec.Command("open", url)
	case "windows":
		browserCmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		if path, err := exec.LookPath("xdg-open"); err == nil {
			browserCmd = exec.Command(path, url)
		}
	}

	if browserCmd != nil {
		if err := browserCmd.Start(); err == nil {
			ui.PrintSuccess(fmt.Sprintf("Opened %s", url))
			return nil
		}
	}

	ui.PrintWarning("Could not open a browser automatically")
	fmt.Println(url)
	return nil
}
