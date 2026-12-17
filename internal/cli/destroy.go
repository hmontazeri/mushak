package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var destroyCmd = &cobra.Command{
	Use:   "destroy",
	Short: "Destroy an app and remove it from the server",
	Long: `Destroy removes an app completely from the server:
- Stops and removes all containers (app and persistent infrastructure)
- Deletes the Git repository
- Removes deployment files, volumes and Docker networks
- Removes Caddy configuration
- Removes local Git remote

Use --dry-run to preview what would be removed, or --keep-volumes/--keep-data
to preserve Docker volumes.

WARNING: This action is irreversible!`,
	RunE: withTimer(runDestroy),
}

var (
	destroyHost        string
	destroyUser        string
	destroyApp         string
	destroyKey         string
	destroyPort        string
	destroyForce       bool
	destroyDryRun      bool
	destroyKeepVolumes bool
	destroyKeepData    bool
)

func init() {
	rootCmd.AddCommand(destroyCmd)

	destroyCmd.Flags().StringVar(&destroyHost, "host", "", "Server hostname or IP")
	destroyCmd.Flags().StringVar(&destroyUser, "user", "", "SSH username")
	destroyCmd.Flags().StringVar(&destroyApp, "app", "", "App name")
	destroyCmd.Flags().StringVar(&destroyKey, "key", "", "SSH key path")
	destroyCmd.Flags().StringVar(&destroyPort, "port", "22", "SSH port")
	destroyCmd.Flags().BoolVar(&destroyForce, "force", false, "Skip confirmation prompt")
	destroyCmd.Flags().BoolVar(&destroyDryRun, "dry-run", false, "Show what would be removed without deleting anything")
	destroyCmd.Flags().BoolVar(&destroyKeepVolumes, "keep-volumes", false, "Preserve Docker volumes when destroying")
	destroyCmd.Flags().BoolVar(&destroyKeepData, "keep-data", false, "Alias for --keep-volumes")
}

type destroyPreview struct {
	containers []string
	volumes    []string
	images     []string
	paths      []string
}

func gatherDestroyPreview(executor *ssh.Executor, app string) destroyPreview {
	script := fmt.Sprintf(`APP=%s
echo "CONTAINERS"
docker ps -a --format '{{.Names}}' 2>/dev/null | grep -E "^mushak-$APP-|^${APP}_" || true
echo "VOLUMES"
docker volume ls -q 2>/dev/null | grep -E "^mushak-$APP-" || true
echo "IMAGES"
docker images --format '{{.Repository}}:{{.Tag}}' 2>/dev/null | grep -E "^mushak-$APP([:-]|$)" || true
echo "PATHS"
[ -d /var/repo/$APP.git ] && echo "/var/repo/$APP.git" || true
[ -d /var/www/$APP ] && echo "/var/www/$APP" || true
[ -f /etc/caddy/apps/$APP.caddy ] && echo "/etc/caddy/apps/$APP.caddy" || true
echo "END"
`, app)

	out, err := executor.Run(script)
	preview := destroyPreview{}
	if err != nil {
		return preview
	}
	var section string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch line {
		case "CONTAINERS", "VOLUMES", "IMAGES", "PATHS":
			section = line
			continue
		case "END":
			section = ""
			continue
		}
		if line == "" {
			continue
		}
		switch section {
		case "CONTAINERS":
			preview.containers = append(preview.containers, line)
		case "VOLUMES":
			preview.volumes = append(preview.volumes, line)
		case "IMAGES":
			preview.images = append(preview.images, line)
		case "PATHS":
			preview.paths = append(preview.paths, line)
		}
	}
	return preview
}

func runDestroy(cmd *cobra.Command, args []string) error {
	var cfg *config.DeployConfig

	// Try to load config from .mushak/mushak.yaml if present
	loadedCfg, loadErr := config.LoadDeployConfig()
	if loadErr == nil {
		cfg = loadedCfg
	}

	// Fill missing flags from the stored deployment config
	if cfg != nil {
		if destroyHost == "" {
			destroyHost = cfg.Host
		}
		if destroyUser == "" {
			destroyUser = cfg.User
		}
		if destroyApp == "" {
			destroyApp = cfg.AppName
		}
		if !cmd.Flags().Changed("port") && cfg.Port != "" {
			destroyPort = cfg.Port
		}
		if destroyKey == "" {
			destroyKey = cfg.KeyPath
		}
	}

	if destroyHost == "" || destroyUser == "" || destroyApp == "" {
		if cfg == nil && loadErr != nil {
			return fmt.Errorf("failed to load config: %w\nPlease provide --host, --user, and --app flags", loadErr)
		}
		return fmt.Errorf("missing required server details. Please provide --host, --user, and --app flags")
	}
	if err := config.ValidateAppName(destroyApp); err != nil {
		return err
	}
	if destroyKey != "" {
		if expanded, err := expandPath(destroyKey); err == nil {
			destroyKey = expanded
		}
	}
	keepVolumes := destroyKeepVolumes || destroyKeepData

	ui.PrintHeader("Mushak Destroy")
	ui.PrintWarning(fmt.Sprintf("WARNING: This will permanently delete app '%s' from %s@%s", destroyApp, destroyUser, destroyHost))
	println()
	boxLines := []string{
		"This will:",
		"  - Stop and remove all containers",
		"  - Delete the Git repository",
		"  - Delete all deployment files",
	}
	if keepVolumes {
		boxLines = append(boxLines, "  - Keep Docker volumes (--keep-volumes)")
	} else {
		boxLines = append(boxLines, "  - Delete all Docker volumes")
	}
	boxLines = append(boxLines,
		"  - Remove Docker networks",
		"  - Remove Caddy configuration",
		"  - Remove local Git remote",
		"",
		"WARNING: THIS ACTION CANNOT BE UNDONE!",
	)
	ui.PrintBox(boxLines)

	// Create SSH client
	ui.PrintInfo("Connecting to server...")
	sshClient, err := ssh.NewClient(ssh.Config{
		Host:    destroyHost,
		Port:    destroyPort,
		User:    destroyUser,
		KeyPath: destroyKey,
	})
	if err != nil {
		return fmt.Errorf("failed to create SSH client: %w", err)
	}

	if err := sshClient.Connect(); err != nil {
		return fmt.Errorf("failed to connect to server: %w", err)
	}
	defer sshClient.Close()

	ui.PrintSuccess("Connected to server")

	executor := ssh.NewExecutor(sshClient)

	// Show exactly which resources would be affected
	preview := gatherDestroyPreview(executor, destroyApp)
	ui.PrintHeader("Resources found")
	if len(preview.containers) == 0 {
		ui.PrintKeyValue("Containers", "none")
	} else {
		ui.PrintKeyValue("Containers", fmt.Sprintf("%d (%s)", len(preview.containers), strings.Join(preview.containers, ", ")))
	}
	if keepVolumes {
		ui.PrintKeyValue("Volumes", fmt.Sprintf("%d (kept due to --keep-volumes)", len(preview.volumes)))
	} else if len(preview.volumes) == 0 {
		ui.PrintKeyValue("Volumes", "none")
	} else {
		ui.PrintKeyValue("Volumes", fmt.Sprintf("%d (%s)", len(preview.volumes), strings.Join(preview.volumes, ", ")))
	}
	if len(preview.images) == 0 {
		ui.PrintKeyValue("Images", "none")
	} else {
		ui.PrintKeyValue("Images", fmt.Sprintf("%d", len(preview.images)))
	}
	if len(preview.paths) == 0 {
		ui.PrintKeyValue("Server paths", "none")
	} else {
		ui.PrintKeyValue("Server paths", strings.Join(preview.paths, ", "))
	}
	println()

	if destroyDryRun {
		ui.PrintSuccess("Dry run complete – nothing was removed")
		return nil
	}

	// Confirm destruction
	if !destroyForce && !globalYes {
		fmt.Printf("\n→ To confirm, type the app name exactly: %s\n", destroyApp)
		confirmed, err := utils.ConfirmDanger(
			"Are you absolutely sure?",
			destroyApp,
		)
		if err != nil {
			return err
		}

		if !confirmed {
			ui.PrintError("App name did not match. Destroy cancelled.")
			return nil
		}
	}

	println()

	// Stop and remove containers (app containers and static infrastructure containers)
	ui.PrintInfo("Stopping containers...")

	containerFilter := fmt.Sprintf("grep -E '^mushak-%s-|^%s_'", destroyApp, destroyApp)

	stopCmd := fmt.Sprintf("docker ps -a --format '{{.Names}}' | %s | xargs -r docker stop", containerFilter)
	if _, err := executor.Run(stopCmd); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to stop containers: %v", err))
	}

	removeCmd := fmt.Sprintf("docker ps -a --format '{{.Names}}' | %s | xargs -r docker rm", containerFilter)
	if _, err := executor.Run(removeCmd); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove containers: %v", err))
	}

	ui.PrintSuccess("Containers stopped and removed")

	// Remove Docker volumes belonging to this app (unless preserved)
	if keepVolumes {
		ui.PrintInfo("Keeping Docker volumes (--keep-volumes)")
	} else {
		ui.PrintInfo("Removing Docker volumes...")
		volumeCmd := fmt.Sprintf("docker volume ls -q | grep -E '^mushak-%s-' | xargs -r docker volume rm", destroyApp)
		if _, err := executor.Run(volumeCmd); err != nil {
			ui.PrintWarning(fmt.Sprintf("Failed to remove volumes: %v", err))
		}
	}

	// Remove app network
	networkName := fmt.Sprintf("mushak-%s-net", destroyApp)
	if _, err := executor.Run(fmt.Sprintf("docker network rm %s", networkName)); err != nil {
		// Network may not exist; ignore
		_ = err
	}
	if keepVolumes {
		ui.PrintSuccess("Networks removed, volumes kept")
	} else {
		ui.PrintSuccess("Volumes and networks removed")
	}

	// Remove app images
	ui.PrintInfo("Removing Docker images...")
	imageCmd := fmt.Sprintf("docker images --format '{{.Repository}}:{{.Tag}}' | grep -E '^mushak-%s([:-]|$)' | xargs -r docker rmi -f", destroyApp)
	if _, err := executor.Run(imageCmd); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove images: %v", err))
	}

	// Remove Git repository
	ui.PrintInfo("Removing Git repository...")
	repoPath := fmt.Sprintf("/var/repo/%s.git", destroyApp)
	if _, err := executor.RunSudo(fmt.Sprintf("rm -rf %s", repoPath)); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove repo: %v", err))
	}
	ui.PrintSuccess("Git repository removed")

	// Remove deployment files
	ui.PrintInfo("Removing deployment files...")
	deployPath := fmt.Sprintf("/var/www/%s", destroyApp)
	if _, err := executor.RunSudo(fmt.Sprintf("rm -rf %s", deployPath)); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove deployment files: %v", err))
	}
	ui.PrintSuccess("Deployment files removed")

	// Remove Caddy configuration
	if err := server.RemoveAppCaddyConfig(executor, destroyApp); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove Caddy config: %v", err))
	}
	println()

	// Remove local Git remote
	if cfg != nil && cfg.RemoteName != "" {
		ui.PrintInfo(fmt.Sprintf("Removing Git remote '%s'...", cfg.RemoteName))
		removeRemoteCmd := exec.Command("git", "remote", "remove", cfg.RemoteName)
		if err := removeRemoteCmd.Run(); err != nil {
			ui.PrintWarning(fmt.Sprintf("Failed to remove git remote: %v", err))
		} else {
			ui.PrintSuccess(fmt.Sprintf("Git remote '%s' removed", cfg.RemoteName))
		}
		println()
	}

	// Remove local .mushak directory
	ui.PrintInfo("Removing local configuration...")
	if err := os.RemoveAll(".mushak"); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to remove .mushak directory: %v", err))
	}
	ui.PrintSuccess("Local configuration removed")

	println()
	ui.PrintSeparator()
	ui.PrintSuccess("App Successfully Destroyed")
	ui.PrintSeparator()
	ui.PrintInfo(fmt.Sprintf("App '%s' has been completely removed from the server.", destroyApp))

	return nil
}
