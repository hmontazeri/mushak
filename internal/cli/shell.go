package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	shellKey     string
	shellService string
)

var shellCmd = &cobra.Command{
	Use:     "shell",
	Aliases: []string{"exec"},
	Short:   "Open an interactive shell or run a command in the application container",
	Long: `Open an interactive bash/shell session directly to the running application container.
This allows you to inspect the container environment, run commands, and debug issues interactively.

If a command is provided, it is executed non-interactively inside the container
(e.g. 'mushak shell ls -la /app' or 'mushak exec env').`,
	RunE: withTimer(runShell),
}

func init() {
	rootCmd.AddCommand(shellCmd)
	shellCmd.Flags().StringVar(&shellKey, "key", "", "SSH key path (default: ~/.ssh/id_ed25519 or ~/.ssh/id_rsa)")
	shellCmd.Flags().StringVar(&shellService, "service", "", "Select a service by name (e.g. web, worker, postgres)")
}

func runShell(cmd *cobra.Command, args []string) error {
	// Load deployment configuration
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	fmt.Printf("→ Connecting to %s@%s...\n", cfg.User, cfg.Host)

	// Create SSH client (flag overrides stored key path when provided)
	sshCfg := sshConfigFromDeploy(cfg)
	if shellKey != "" {
		sshCfg.KeyPath = shellKey
	}
	client, err := ssh.NewClient(sshCfg)
	if err != nil {
		return fmt.Errorf("failed to create SSH client: %w", err)
	}

	if err := client.Connect(); err != nil {
		return fmt.Errorf("failed to connect to server: %w", err)
	}
	defer client.Close()

	executor := ssh.NewExecutor(client)

	// Find the running container for this app
	// Try multiple patterns to handle different naming conventions:
	// 1. Mushak's naming: mushak-<app>-<sha>-<service> (new override pattern)
	// 2. Mushak's old naming: mushak-<app>-<sha>-<service>-1
	// 3. Infrastructure: <app>_<service> (e.g., myapp_postgres)
	// Prioritize the web service container
	patterns := []string{
		fmt.Sprintf("mushak-%s-.*-web$", cfg.AppName), // Mushak override naming with web service
		fmt.Sprintf("mushak-%s-.*-web-", cfg.AppName), // Mushak compose naming with web service
		fmt.Sprintf("mushak-%s-", cfg.AppName),        // Any Mushak container for this app
		fmt.Sprintf("%s[_-]web", cfg.AppName),         // Infrastructure or legacy naming with web
		fmt.Sprintf("%s[_-]", cfg.AppName),            // Any container for app
	}

	if shellService != "" {
		customPatterns := []string{
			shellService,
			fmt.Sprintf("mushak-%s-.*-%s", cfg.AppName, shellService),
			fmt.Sprintf("%s[_-]%s", cfg.AppName, shellService),
		}
		patterns = append(customPatterns, patterns...)
	}

	var containerID string
	for _, pattern := range patterns {
		findCmd := fmt.Sprintf("docker ps --filter 'name=%s' --format '{{.ID}}' | head -n 1", pattern)
		result, err := executor.Run(findCmd)
		if err == nil && strings.TrimSpace(result) != "" {
			containerID = strings.TrimSpace(result)
			break
		}
	}

	if containerID == "" {
		return fmt.Errorf("no running container found for app '%s'\nCheck 'mushak status' or deploy first with 'mushak deploy'", cfg.AppName)
	}

	// Non-interactive command execution: mushak shell/exec <command...>
	if len(args) > 0 {
		quoted := make([]string, 0, len(args))
		for _, arg := range args {
			quoted = append(quoted, shellQuote(arg))
		}
		dockerCmd := fmt.Sprintf("docker exec %s %s", containerID, strings.Join(quoted, " "))
		if err := executor.StreamRun(dockerCmd, os.Stdout, os.Stderr); err != nil {
			return fmt.Errorf("command failed: %w", err)
		}
		return nil
	}

	fmt.Printf("→ Opening shell in container %s...\n", containerID)

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("shell requires an interactive terminal")
	}

	// Set terminal to raw mode
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return fmt.Errorf("failed to set terminal to raw mode: %w", err)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	// Run interactive shell (fall back to sh in minimal images)
	dockerCmd := fmt.Sprintf("docker exec -it %s sh -c 'command -v bash >/dev/null 2>&1 && exec bash || exec sh'", containerID)

	if err := executor.RunInteractive(dockerCmd, os.Stdin, os.Stdout, os.Stderr); err != nil {
		return fmt.Errorf("interactive session ended with error: %w", err)
	}

	return nil
}
