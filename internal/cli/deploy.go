package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploy the current branch to the server",
	Long: `Deploy pushes your code to the server's Git repository, which triggers
the post-receive hook to build and deploy your application with zero downtime.`,
	RunE: withTimer(runDeploy),
}

var deployForce bool
var deployNoCache bool
var deployDryRun bool

func init() {
	rootCmd.AddCommand(deployCmd)

	deployCmd.Flags().BoolVarP(&deployForce, "force", "f", false, "Force push to server")
	deployCmd.Flags().BoolVar(&deployNoCache, "no-cache", false, "Do not use cache when building the image")
	deployCmd.Flags().BoolVar(&deployDryRun, "dry-run", false, "Show the deployment plan without deploying")
}

func runDeploy(cmd *cobra.Command, args []string) error {
	// Load deployment configuration
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	// Validate we're in a git repository
	if !isGitRepo() {
		return fmt.Errorf("not a git repository")
	}

	// Get current branch
	currentBranch, err := getCurrentBranch()
	if err != nil {
		return fmt.Errorf("failed to get current branch: %w", err)
	}

	// Get commit summary and working-tree state for the preflight overview
	commitSummary, err := getCommitSummary()
	if err != nil {
		return fmt.Errorf("failed to read current commit: %w", err)
	}
	changes, err := getWorkingTreeChanges()
	if err != nil {
		return fmt.Errorf("failed to check working tree: %w", err)
	}

	ui.PrintHeader("Mushak Deployment")
	ui.PrintKeyValue("App", cfg.AppName)
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("Branch", fmt.Sprintf("%s -> %s", currentBranch, cfg.Branch))
	ui.PrintKeyValue("Domain", fmt.Sprintf("https://%s", cfg.Domain))
	ui.PrintKeyValue("Commit", commitSummary)
	if len(changes) > 0 {
		ui.PrintKeyValue("Working tree", fmt.Sprintf("dirty (%d uncommitted change(s))", len(changes)))
	} else {
		ui.PrintKeyValue("Working tree", "clean")
	}
	if deployNoCache {
		ui.PrintKeyValue("Cache", "Disabled")
	}
	if envFile, err := utils.DetectLocalEnvFile(); err == nil {
		ui.PrintKeyValue("Local env", envFile)
	} else {
		ui.PrintKeyValue("Local env", "none")
	}
	println()

	// Verify git remote exists
	checkCmd := exec.Command("git", "remote", "get-url", cfg.RemoteName)
	if err := checkCmd.Run(); err != nil {
		return fmt.Errorf("git remote '%s' not found. Please run 'mushak init' first", cfg.RemoteName)
	}

	// Load application configuration (optional mushak.yaml in repo root)
	appCfg, err := config.LoadConfig("mushak.yaml")
	if err != nil {
		return fmt.Errorf("invalid mushak.yaml: %w", err)
	}

	// Check if current branch matches configured branch
	if currentBranch != cfg.Branch {
		ui.PrintWarning(fmt.Sprintf("You're on branch '%s' but configured to deploy '%s'", currentBranch, cfg.Branch))
		ui.PrintInfo(fmt.Sprintf("Your current HEAD will be pushed to '%s' on the server.", cfg.Branch))
		confirmed, err := confirmPrompt("Continue with branch mismatch?")
		if err != nil {
			return err
		}
		if !confirmed {
			ui.PrintInfo("Deployment cancelled.")
			return nil
		}
		println()
	}

	// Warn about uncommitted local changes (they are not part of the push)
	if len(changes) > 0 {
		ui.PrintWarning("Uncommitted changes are NOT included in the deployment:")
		for i, line := range changes {
			if i >= 5 {
				fmt.Printf("  ... and %d more\n", len(changes)-5)
				break
			}
			fmt.Printf("  %s\n", line)
		}
		confirmed, err := confirmPrompt("Continue deploying committed state?")
		if err != nil {
			return err
		}
		if !confirmed {
			ui.PrintInfo("Deployment cancelled.")
			return nil
		}
		println()
	}

	if deployDryRun {
		ui.PrintSuccess("Dry run complete – no deployment triggered")
		return nil
	}

	// Single SSH connection: check/upload env file and update the deployment hook
	prepareServer(cfg, appCfg)
	println()

	// Build push command
	pushArgs := []string{"push", cfg.RemoteName, fmt.Sprintf("HEAD:refs/heads/%s", cfg.Branch)}
	if deployForce {
		pushArgs = append(pushArgs, "--force")
	}

	ui.PrintInfo("Pushing to server...")
	println()

	// Execute git push with output streaming
	pushCmd := exec.Command("git", pushArgs...)
	pushCmd.Stdout = os.Stdout
	pushCmd.Stderr = os.Stderr
	pushCmd.Stdin = os.Stdin

	if err := pushCmd.Run(); err != nil {
		return fmt.Errorf("deployment failed: %w", err)
	}

	ui.PrintSuccess("Deployment pushed successfully")
	ui.PrintInfo("Check the result with 'mushak status'")
	return nil
}

func getCurrentBranch() (string, error) {
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(output)), nil
}

// getCommitSummary returns the short SHA and subject of HEAD.
func getCommitSummary() (string, error) {
	cmd := exec.Command("git", "log", "-1", "--format=%h %s")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

// getWorkingTreeChanges returns porcelain status lines for uncommitted changes.
func getWorkingTreeChanges() ([]string, error) {
	cmd := exec.Command("git", "status", "--porcelain")
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var changes []string
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line != "" {
			changes = append(changes, line)
		}
	}
	return changes, nil
}

// prepareServer checks/uploads the env file and refreshes the deployment hook
// on the server using a single SSH connection.
func prepareServer(cfg *config.DeployConfig, appCfg *config.AppConfig) {
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		ui.PrintWarning(fmt.Sprintf("Could not prepare server before push: %v", err))
		return
	}
	defer client.Close()

	if err := checkAndUploadEnvFile(executor, cfg); err != nil {
		ui.PrintWarning(fmt.Sprintf("%v", err))
	}

	ui.PrintInfo("Updating deployment hook...")
	if err := installHook(executor, cfg, appCfg, deployNoCache); err != nil {
		ui.PrintWarning(fmt.Sprintf("Failed to update deployment hook: %v", err))
	} else {
		ui.PrintSuccess("Deployment hook updated")
	}
}

// checkAndUploadEnvFile checks if env file exists on server, if not prompts to upload local
func checkAndUploadEnvFile(executor *ssh.Executor, cfg *config.DeployConfig) error {
	// Check if local env file exists
	localEnvFile, err := utils.DetectLocalEnvFile()
	if err != nil {
		// No local env file, nothing to do
		return nil
	}

	// Check if .env.prod or .env exists on server
	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", cfg.AppName)
	envPath := fmt.Sprintf("/var/www/%s/.env", cfg.AppName)

	envStatus, _ := executor.Run(fmt.Sprintf("if [ -f %s ]; then echo prod; elif [ -f %s ]; then echo env; fi", envProdPath, envPath))

	// If env file exists on server, do nothing
	if strings.TrimSpace(envStatus) != "" {
		if strings.TrimSpace(envStatus) == "prod" {
			ui.PrintSuccess("Environment file: .env.prod")
		} else {
			ui.PrintSuccess("Environment file: .env")
		}
		return nil
	}

	// Server has no env file, but we have one locally
	count, _ := utils.CountEnvVars(localEnvFile)
	if count == 0 {
		return nil
	}

	// Get preview of variables
	keys, _ := utils.GetEnvVarKeys(localEnvFile)
	preview := ""
	if len(keys) > 0 {
		displayKeys := keys
		if len(keys) > 3 {
			displayKeys = keys[:3]
		}
		preview = fmt.Sprintf(" (%s", displayKeys[0])
		for i := 1; i < len(displayKeys); i++ {
			preview += ", " + displayKeys[i]
		}
		if len(keys) > 3 {
			preview += fmt.Sprintf(", +%d more", len(keys)-3)
		}
		preview += ")"
	}

	ui.PrintWarning("No environment file found on server")
	ui.PrintSuccess(fmt.Sprintf("Found local %s with %d variable%s%s", localEnvFile, count, pluralize(count), preview))

	// Prompt user
	confirmed, err := confirmPrompt("→ Upload to server?")
	if err != nil {
		return err
	}
	if !confirmed {
		ui.PrintInfo("Skipped. Use 'mushak env push' to upload later")
		return nil
	}

	// Read and upload
	content, err := os.ReadFile(localEnvFile)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", localEnvFile, err)
	}

	// Determine target (prefer .env.prod)
	targetFile := ".env.prod"
	if localEnvFile == ".env" {
		targetFile = ".env"
	}

	targetPath := fmt.Sprintf("/var/www/%s/%s", cfg.AppName, targetFile)
	if err := executor.WriteFileSecure(targetPath, string(content)); err != nil {
		return fmt.Errorf("failed to upload: %w", err)
	}

	ui.PrintSuccess(fmt.Sprintf("Uploaded %s to server", localEnvFile))
	return nil
}

func pluralize(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}
