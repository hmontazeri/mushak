package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/hmontazeri/mushak/internal/utils"
	"github.com/spf13/cobra"
)

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Manage environment variables",
	Long:  `Manage environment variables for your application.`,
}

var envSetCmd = &cobra.Command{
	Use:   "set [KEY=VALUE]...",
	Short: "Set environment variables and redeploy",
	Long: `Set environment variables for the application and trigger a redeployment/restart.
This will update the .env file on the server and restart the application to apply changes.

Example:
  mushak env set DB_HOST=localhost DB_PORT=5432`,
	Args: cobra.MinimumNArgs(1),
	RunE: withTimer(runEnvSet),
}

var envPushCmd = &cobra.Command{
	Use:   "push [file]",
	Short: "Upload local environment file to server",
	Long: `Upload a local .env file to the server.
If no file is specified, automatically detects and uses .env.prod, .env.production, or .env.

Example:
  mushak env push                    # Auto-detect and upload
  mushak env push .env.production    # Upload specific file`,
	RunE: withTimer(runEnvPush),
}

var envPullCmd = &cobra.Command{
	Use:   "pull",
	Short: "Download environment file from server",
	Long: `Download the environment file from the server to local .env.prod.

Example:
  mushak env pull`,
	RunE: withTimer(runEnvPull),
}

var envDiffCmd = &cobra.Command{
	Use:   "diff",
	Short: "Compare local and server environment files",
	Long: `Show differences between local and server environment files.

Example:
  mushak env diff`,
	RunE: withTimer(runEnvDiff),
}

var envListCmd = &cobra.Command{
	Use:   "list",
	Short: "List environment variables on the server",
	Long: `List the environment variables stored in the server's .env.prod or .env file.
Values are masked by default; use --reveal to show them.`,
	RunE: runEnvList,
}

var envGetCmd = &cobra.Command{
	Use:   "get KEY",
	Short: "Print a single environment variable from the server",
	Args:  cobra.ExactArgs(1),
	RunE:  runEnvGet,
}

var envUnsetCmd = &cobra.Command{
	Use:   "unset KEY [KEY...]",
	Short: "Remove environment variables and redeploy",
	Args:  cobra.MinimumNArgs(1),
	RunE:  withTimer(runEnvUnset),
}

var envEditCmd = &cobra.Command{
	Use:   "edit",
	Short: "Edit the server environment file in your editor and redeploy",
	Long: `Download the server environment file to a temporary file, open it in
$VISUAL/$EDITOR (fallback: vi), upload changes and trigger a redeploy.`,
	RunE: withTimer(runEnvEdit),
}

var envPushDeploy bool
var envListReveal bool
var envListJSON bool
var envDiffReveal bool

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func init() {
	rootCmd.AddCommand(envCmd)
	envCmd.AddCommand(envSetCmd)
	envCmd.AddCommand(envPushCmd)
	envCmd.AddCommand(envPullCmd)
	envCmd.AddCommand(envDiffCmd)
	envCmd.AddCommand(envListCmd)
	envCmd.AddCommand(envGetCmd)
	envCmd.AddCommand(envUnsetCmd)
	envCmd.AddCommand(envEditCmd)

	envPushCmd.Flags().BoolVarP(&envPushDeploy, "deploy", "d", false, "Trigger a redeployment after pushing environment file")
	envListCmd.Flags().BoolVar(&envListReveal, "reveal", false, "Show variable values (default: masked)")
	envListCmd.Flags().BoolVar(&envListJSON, "json", false, "Output variables as JSON")
	envDiffCmd.Flags().BoolVar(&envDiffReveal, "reveal", false, "Show differing values (default: keys only)")
}

func runEnvSet(cmd *cobra.Command, args []string) error {
	// Parse input args into map
	updates := make(map[string]string)
	for _, arg := range args {
		parts := strings.SplitN(arg, "=", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid argument: %s. Must be KEY=VALUE", arg)
		}
		key := parts[0]
		if !envKeyRe.MatchString(key) {
			return fmt.Errorf("invalid environment variable name %q", key)
		}
		if strings.ContainsAny(parts[1], "\r\n") {
			return fmt.Errorf("invalid value for %s: must not contain newlines", key)
		}
		updates[key] = parts[1]
	}

	// Load setup
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Env Set")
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

	// Try .env.prod first, then .env (prefer .env.prod for production deployments)
	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", cfg.AppName)
	envPath := fmt.Sprintf("/var/www/%s/.env", cfg.AppName)

	var currentContent string
	var targetPath string

	// Check which env file exists, prefer .env.prod
	if out, err := executor.Run("cat " + envProdPath); err == nil {
		currentContent = out
		targetPath = envProdPath
		ui.PrintInfo("Using existing .env.prod")
	} else if out, err := executor.Run("cat " + envPath); err == nil {
		currentContent = out
		targetPath = envPath
		ui.PrintInfo("Using existing .env")
	} else {
		// Neither exists, create .env.prod by default
		targetPath = envProdPath
		ui.PrintInfo("Creating new .env.prod")
	}

	newContent := updateEnvFile(currentContent, updates)

	// Write back and redeploy
	ui.PrintInfo("Updating environment file...")
	backupRemoteEnv(executor, targetPath)
	if err := applyEnvFileAndRedeploy(executor, cfg, targetPath, newContent); err != nil {
		return err
	}

	return nil
}

// backupRemoteEnv keeps a .bak copy of the existing env file before overwriting.
func backupRemoteEnv(executor *ssh.Executor, path string) {
	q := shellQuote(path)
	_, _ = executor.Run(fmt.Sprintf("if sudo test -f %s; then sudo cp %s %s; fi", q, q, shellQuote(path+".bak")))
}

// remoteEnvFile returns the server env file path, content and whether it exists.
func remoteEnvFile(executor *ssh.Executor, appName string) (string, string, bool, error) {
	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", appName)
	envPath := fmt.Sprintf("/var/www/%s/.env", appName)
	if out, err := executor.Run("cat " + envProdPath); err == nil {
		return envProdPath, out, true, nil
	}
	if out, err := executor.Run("cat " + envPath); err == nil {
		return envPath, out, true, nil
	}
	return envProdPath, "", false, nil
}

// applyEnvFileAndRedeploy writes the env file, refreshes the hook and redeploys.
func applyEnvFileAndRedeploy(executor *ssh.Executor, cfg *config.DeployConfig, targetPath, content string) error {
	if err := executor.WriteFileSecure(targetPath, content); err != nil {
		return fmt.Errorf("failed to write environment file: %w", err)
	}
	ui.PrintSuccess(fmt.Sprintf("Updated %s", targetPath))

	appCfg, err := config.LoadConfig("mushak.yaml")
	if err != nil {
		return fmt.Errorf("invalid mushak.yaml: %w", err)
	}

	ui.PrintInfo("Updating deployment hook...")
	if err := installHook(executor, cfg, appCfg, false); err != nil {
		return fmt.Errorf("failed to update hook: %w", err)
	}
	ui.PrintSuccess("Updated deployment hook")

	ui.PrintInfo("Triggering redeploy...")
	if err := server.TriggerRedeploy(executor, cfg); err != nil {
		return err
	}
	return nil
}

func runEnvList(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	path, content, exists, err := remoteEnvFile(executor, cfg.AppName)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no environment file found on server (use 'mushak env push')")
	}
	vars, _ := utils.ParseEnvString(content)

	if envListJSON {
		out := make(map[string]string, len(vars))
		for k, v := range vars {
			if envListReveal {
				out[k] = v
			} else {
				out[k] = "***"
			}
		}
		encoded, err := json.MarshalIndent(map[string]interface{}{"file": path, "variables": out}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	ui.PrintHeader("Mushak Env List")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	ui.PrintKeyValue("File", path)
	println()

	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		value := "***"
		if envListReveal {
			value = vars[k]
		}
		fmt.Printf("  %s=%s\n", k, value)
	}
	println()
	ui.PrintInfo("Use 'mushak env list --reveal' to show values")
	return nil
}

func runEnvGet(cmd *cobra.Command, args []string) error {
	key := args[0]
	if !envKeyRe.MatchString(key) {
		return fmt.Errorf("invalid environment variable name %q", key)
	}
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	_, content, exists, err := remoteEnvFile(executor, cfg.AppName)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no environment file found on server")
	}
	vars, _ := utils.ParseEnvString(content)
	value, ok := vars[key]
	if !ok {
		return fmt.Errorf("variable %s not found on server", key)
	}
	fmt.Println(value)
	return nil
}

func runEnvUnset(cmd *cobra.Command, args []string) error {
	keys := make(map[string]bool)
	for _, key := range args {
		if !envKeyRe.MatchString(key) {
			return fmt.Errorf("invalid environment variable name %q", key)
		}
		keys[key] = true
	}

	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}
	ui.PrintHeader("Mushak Env Unset")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	println()

	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	targetPath, content, exists, err := remoteEnvFile(executor, cfg.AppName)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no environment file found on server")
	}

	newContent := removeEnvKeys(content, keys)
	if newContent == content {
		ui.PrintWarning("No matching variables found; nothing changed")
		return nil
	}

	backupRemoteEnv(executor, targetPath)
	if err := applyEnvFileAndRedeploy(executor, cfg, targetPath, newContent); err != nil {
		return err
	}
	return nil
}

// removeEnvKeys removes matching variables while preserving comments/empty lines.
func removeEnvKeys(content string, keys map[string]bool) string {
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		check := trimmed
		if strings.HasPrefix(check, "export ") {
			check = strings.TrimSpace(strings.TrimPrefix(check, "export "))
		}
		parts := strings.SplitN(check, "=", 2)
		if len(parts) == 2 && keys[strings.TrimSpace(parts[0])] {
			continue
		}
		out = append(out, line)
	}
	result := strings.Join(out, "\n")
	if result != "" {
		result += "\n"
	}
	return result
}

func runEnvEdit(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	targetPath, original, exists, err := remoteEnvFile(executor, cfg.AppName)
	if err != nil {
		return err
	}
	if !exists {
		ui.PrintInfo("No env file on server yet; creating .env.prod")
	}

	tmpFile, err := os.CreateTemp("", "mushak-env-*.env")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	if err := os.Chmod(tmpPath, 0600); err != nil {
		tmpFile.Close()
		return err
	}
	if _, err := tmpFile.WriteString(original); err != nil {
		tmpFile.Close()
		return err
	}
	tmpFile.Close()

	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	ui.PrintInfo(fmt.Sprintf("Opening %s in %s...", tmpPath, editor))
	editCmd := exec.Command("sh", "-c", editor+" "+shellQuote(tmpPath))
	editCmd.Stdin = os.Stdin
	editCmd.Stdout = os.Stdout
	editCmd.Stderr = os.Stderr
	if err := editCmd.Run(); err != nil {
		return fmt.Errorf("editor exited with error: %w", err)
	}

	updated, err := os.ReadFile(tmpPath)
	if err != nil {
		return fmt.Errorf("failed to read edited file: %w", err)
	}
	if string(updated) == original {
		ui.PrintInfo("No changes made")
		return nil
	}

	if !globalYes {
		confirmed, err := confirmPrompt("Apply changes to the server and redeploy?")
		if err != nil {
			return err
		}
		if !confirmed {
			ui.PrintInfo("Changes discarded")
			return nil
		}
	}

	// Ensure trailing newline if non-empty
	newContent := string(updated)
	if newContent != "" && !strings.HasSuffix(newContent, "\n") {
		newContent += "\n"
	}
	backupRemoteEnv(executor, targetPath)
	return applyEnvFileAndRedeploy(executor, cfg, targetPath, newContent)
}

// updateEnvFile updates environment variables in the content string
func updateEnvFile(content string, updates map[string]string) string {
	lines := strings.Split(content, "\n")
	// If the file ends with a newline, Split returns an empty string at the end.
	// We want to process that only if it's not the only empty string of an empty file.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	seen := make(map[string]bool)
	var newLines []string

	// Process existing lines
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Keep empty lines and comments
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			newLines = append(newLines, line)
			continue
		}

		// Support optional "export " prefix
		prefix := ""
		if strings.HasPrefix(trimmed, "export ") {
			prefix = "export "
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		}

		// Check if line is KEY=VALUE
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			if val, ok := updates[key]; ok {
				newLines = append(newLines, fmt.Sprintf("%s%s=%s", prefix, key, val))
				seen[key] = true
			} else {
				// Keep existing
				newLines = append(newLines, line)
			}
		} else {
			// Not a valid env line (maybe malformed), keep it
			newLines = append(newLines, line)
		}
	}

	// Append new keys
	var newKeys []string
	for k := range updates {
		if !seen[k] {
			newKeys = append(newKeys, k)
		}
	}
	sort.Strings(newKeys)

	for _, k := range newKeys {
		newLines = append(newLines, fmt.Sprintf("%s=%s", k, updates[k]))
	}

	// Join with newlines
	result := strings.Join(newLines, "\n")
	// Ensure single trailing newline
	if result != "" {
		result += "\n"
	}

	return result
}

func runEnvPush(cmd *cobra.Command, args []string) error {
	// Determine which file to upload
	var envFile string
	var err error

	if len(args) > 0 {
		// User specified a file
		envFile = args[0]
		if _, err := os.Stat(envFile); err != nil {
			return fmt.Errorf("file not found: %s", envFile)
		}
	} else {
		// Auto-detect
		envFile, err = utils.DetectLocalEnvFile()
		if err != nil {
			return fmt.Errorf("no environment file found. Tried: .env.prod, .env.production, .env")
		}
	}

	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Env Push")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	ui.PrintKeyValue("Local file", envFile)
	println()

	// Read file
	content, err := os.ReadFile(envFile)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", envFile, err)
	}

	// Show preview
	count, _ := utils.CountEnvVars(envFile)
	ui.PrintInfo(fmt.Sprintf("Uploading %d variable%s...", count, pluralizeEnv(count)))

	// Connect SSH
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", cfg.AppName)
	baseName := filepath.Base(envFile)

	// Determine target path. The post-receive hook prefers .env.prod, so when
	// pushing a plain .env file and .env.prod already exists on the server,
	// update .env.prod (otherwise the upload would be silently ignored).
	targetFile := ".env.prod"
	if baseName == ".env" {
		if exists, _ := executor.FileExists(envProdPath); !exists {
			targetFile = ".env"
		}
	}

	targetPath := fmt.Sprintf("/var/www/%s/%s", cfg.AppName, targetFile)
	backupRemoteEnv(executor, targetPath)
	if err := executor.WriteFileSecure(targetPath, string(content)); err != nil {
		return fmt.Errorf("failed to upload: %w", err)
	}

	ui.PrintSuccess("Environment file uploaded")
	ui.PrintKeyValue("Target", targetPath)
	println()

	if envPushDeploy {
		appCfg, err := config.LoadConfig("mushak.yaml")
		if err != nil {
			return fmt.Errorf("invalid mushak.yaml: %w", err)
		}
		if err := installHook(executor, cfg, appCfg, false); err != nil {
			ui.PrintWarning(fmt.Sprintf("Failed to update deployment hook: %v", err))
		}
		if err := server.TriggerRedeploy(executor, cfg); err != nil {
			return err
		}
	} else {
		ui.PrintInfo("Run 'mushak deploy' to apply changes")
	}

	return nil
}

func runEnvPull(cmd *cobra.Command, args []string) error {
	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Env Pull")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
	ui.PrintKeyValue("App", cfg.AppName)
	println()

	// Connect SSH
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	// Try .env.prod first, then .env
	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", cfg.AppName)
	envPath := fmt.Sprintf("/var/www/%s/.env", cfg.AppName)

	var content string
	var sourcePath string

	if out, err := executor.Run(fmt.Sprintf("cat %s", envProdPath)); err == nil {
		content = out
		sourcePath = envProdPath
	} else if out, err := executor.Run(fmt.Sprintf("cat %s", envPath)); err == nil {
		content = out
		sourcePath = envPath
	} else {
		return fmt.Errorf("no environment file found on server")
	}

	ui.PrintInfo(fmt.Sprintf("Downloading from %s...", sourcePath))

	// Write to local .env.prod with owner-only permissions
	localPath := ".env.prod"
	if existing, err := os.ReadFile(localPath); err == nil {
		if err := os.WriteFile(localPath+".bak", existing, 0600); err != nil {
			ui.PrintWarning(fmt.Sprintf("Could not back up existing %s: %v", localPath, err))
		} else {
			ui.PrintInfo(fmt.Sprintf("Backed up existing %s to %s.bak", localPath, localPath))
		}
	}
	if err := os.WriteFile(localPath, []byte(content), 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", localPath, err)
	}
	_ = os.Chmod(localPath, 0600)

	count, _ := utils.CountEnvVars(localPath)
	ui.PrintSuccess(fmt.Sprintf("Downloaded %d variable%s to %s", count, pluralizeEnv(count), localPath))

	return nil
}

func runEnvDiff(cmd *cobra.Command, args []string) error {
	// Detect local env file
	localFile, err := utils.DetectLocalEnvFile()
	if err != nil {
		return fmt.Errorf("no local environment file found")
	}

	// Load config
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	ui.PrintHeader("Mushak Env Diff")
	ui.PrintKeyValue("Local", localFile)
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s (%s)", cfg.User, cfg.Host, cfg.AppName))
	println()

	// Read local
	localVars, err := utils.ParseEnvFile(localFile)
	if err != nil {
		return fmt.Errorf("failed to parse local file: %w", err)
	}

	// Connect and read remote
	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	// Try .env.prod first, then .env
	envProdPath := fmt.Sprintf("/var/www/%s/.env.prod", cfg.AppName)
	envPath := fmt.Sprintf("/var/www/%s/.env", cfg.AppName)

	var remoteContent string
	if out, err := executor.Run(fmt.Sprintf("cat %s", envProdPath)); err == nil {
		remoteContent = out
	} else if out, err := executor.Run(fmt.Sprintf("cat %s", envPath)); err == nil {
		remoteContent = out
	} else {
		return fmt.Errorf("no environment file found on server")
	}

	// Parse remote
	remoteVars, _ := utils.ParseEnvString(remoteContent)

	// Compare
	allKeys := make(map[string]bool)
	for k := range localVars {
		allKeys[k] = true
	}
	for k := range remoteVars {
		allKeys[k] = true
	}

	keys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	hasChanges := false
	for _, key := range keys {
		localVal, localExists := localVars[key]
		remoteVal, remoteExists := remoteVars[key]

		if !remoteExists {
			fmt.Println(ui.Success(fmt.Sprintf("+ %s (only in local)", key)))
			hasChanges = true
		} else if !localExists {
			fmt.Println(ui.Error(fmt.Sprintf("- %s (only on server)", key)))
			hasChanges = true
		} else if localVal != remoteVal {
			if envDiffReveal {
				fmt.Println(ui.Warning(fmt.Sprintf("≠ %s (local: %s, server: %s)", key, localVal, remoteVal)))
			} else {
				fmt.Println(ui.Warning(fmt.Sprintf("≠ %s (values differ)", key)))
			}
			hasChanges = true
		}
	}

	if !hasChanges {
		ui.PrintSuccess("No differences found")
	} else {
		println()
		ui.PrintInfo("Use 'mushak env push' to upload local changes")
		ui.PrintInfo("Use 'mushak env pull' to download server version")
	}

	return nil
}

func pluralizeEnv(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}
