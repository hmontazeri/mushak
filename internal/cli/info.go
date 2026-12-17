package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var infoJSON bool

var infoCmd = &cobra.Command{
	Use:   "info",
	Short: "Show local Mushak configuration and project details",
	Long: `Show the local deployment configuration (.mushak/mushak.yaml),
mushak.yaml project settings and detected environment file without connecting
to the server.`,
	RunE: runInfo,
}

func init() {
	rootCmd.AddCommand(infoCmd)
	infoCmd.Flags().BoolVar(&infoJSON, "json", false, "Output info as JSON")
}

type infoOutput struct {
	ConfigFile string            `json:"config_file"`
	AppName    string            `json:"app_name"`
	Host       string            `json:"host"`
	User       string            `json:"user"`
	Port       string            `json:"port"`
	KeyPath    string            `json:"key_path,omitempty"`
	Domain     string            `json:"domain"`
	URL        string            `json:"url"`
	Branch     string            `json:"branch"`
	RemoteName string            `json:"remote_name"`
	EnvFile    string            `json:"env_file,omitempty"`
	AppConfig  *config.AppConfig `json:"app_config,omitempty"`
}

func runInfo(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	envFile, _ := utils.DetectLocalEnvFile()
	appCfg, appCfgErr := config.LoadConfig("mushak.yaml")

	out := infoOutput{
		ConfigFile: ".mushak/mushak.yaml",
		AppName:    cfg.AppName,
		Host:       cfg.Host,
		User:       cfg.User,
		Port:       cfg.Port,
		KeyPath:    cfg.KeyPath,
		Domain:     cfg.Domain,
		URL:        "https://" + cfg.Domain,
		Branch:     cfg.Branch,
		RemoteName: cfg.RemoteName,
		EnvFile:    envFile,
	}
	if _, err := os.Stat("mushak.yaml"); err == nil && appCfgErr == nil {
		out.AppConfig = appCfg
	}

	if infoJSON {
		encoded, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	ui.PrintHeader("Mushak Info")
	ui.PrintKeyValue("Config file", out.ConfigFile)
	ui.PrintKeyValue("App", out.AppName)
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s (port %s)", out.User, out.Host, out.Port))
	if out.KeyPath != "" {
		ui.PrintKeyValue("SSH key", out.KeyPath)
	}
	ui.PrintKeyValue("Domain", out.URL)
	ui.PrintKeyValue("Branch", out.Branch)
	ui.PrintKeyValue("Git remote", out.RemoteName)
	if out.EnvFile != "" {
		if count, err := utils.CountEnvVars(out.EnvFile); err == nil {
			ui.PrintKeyValue("Local env", fmt.Sprintf("%s (%d variables)", out.EnvFile, count))
		} else {
			ui.PrintKeyValue("Local env", out.EnvFile)
		}
	} else {
		ui.PrintKeyValue("Local env", "none")
	}

	println()
	ui.PrintInfo("mushak.yaml:")
	if appCfgErr != nil {
		ui.PrintWarning(fmt.Sprintf("  invalid: %v", appCfgErr))
	} else if _, err := os.Stat("mushak.yaml"); err != nil {
		ui.PrintInfo("  not present (using defaults/auto-detection)")
	} else {
		ui.PrintKeyValue("  internal_port", fmt.Sprintf("%d", out.AppConfig.InternalPort))
		ui.PrintKeyValue("  health_path", out.AppConfig.HealthPath)
		ui.PrintKeyValue("  health_timeout", fmt.Sprintf("%d", out.AppConfig.HealthTimeout))
		if out.AppConfig.ServiceName != "" {
			ui.PrintKeyValue("  service_name", out.AppConfig.ServiceName)
		}
		if len(out.AppConfig.PersistentServices) > 0 {
			ui.PrintKeyValue("  persistent_services", fmt.Sprintf("%v", out.AppConfig.PersistentServices))
		}
		ui.PrintKeyValue("  cache_limit", out.AppConfig.CacheLimit)
	}
	println()
	return nil
}
