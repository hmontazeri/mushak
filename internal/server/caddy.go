package server

import (
	"fmt"
	"strings"

	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
)

const caddyImportLine = "import /etc/caddy/apps/*.caddy"

// InitializeCaddyMultiApp sets up Caddy for multi-app support
func InitializeCaddyMultiApp(executor *ssh.Executor) error {
	ui.PrintInfo("Initializing Caddy multi-app setup...")

	// Create apps directory
	if _, err := executor.RunSudo("mkdir -p /etc/caddy/apps"); err != nil {
		return fmt.Errorf("failed to create Caddy apps directory: %w", err)
	}

	// Check if main Caddyfile already has the import statement
	exists, _ := executor.FileExists("/etc/caddy/Caddyfile")

	mainCaddyfile := `# Mushak multi-app Caddyfile
# Import all app configurations
import /etc/caddy/apps/*.caddy
`

	if !exists {
		// Create new Caddyfile with import statement
		if err := executor.WriteFileSudo("/etc/caddy/Caddyfile", mainCaddyfile); err != nil {
			return fmt.Errorf("failed to create main Caddyfile: %w", err)
		}
	} else {
		// Read existing config and only add the import if it is missing.
		content, err := executor.RunSudo("cat /etc/caddy/Caddyfile")
		if err != nil {
			return fmt.Errorf("failed to read Caddyfile: %w", err)
		}

		if !strings.Contains(content, caddyImportLine) {
			// Backup existing Caddyfile
			if _, err := executor.RunSudo("cp /etc/caddy/Caddyfile /etc/caddy/Caddyfile.backup"); err != nil {
				return fmt.Errorf("failed to backup Caddyfile: %w", err)
			}

			merged := content
			if !strings.HasSuffix(merged, "\n") {
				merged += "\n"
			}
			merged += "\n# Mushak apps\n" + caddyImportLine + "\n"

			if err := executor.WriteFileSudo("/etc/caddy/Caddyfile", merged); err != nil {
				return fmt.Errorf("failed to update Caddyfile: %w", err)
			}

			ui.PrintWarning("Existing Caddyfile backed up to /etc/caddy/Caddyfile.backup")
		} else if strings.TrimSpace(content) != strings.TrimSpace(mainCaddyfile) {
			ui.PrintInfo("Caddy multi-app import already configured")
		}
	}

	ui.PrintSuccess("Caddy multi-app setup initialized")
	return nil
}

// CreateAppCaddyConfig creates or updates the Caddy config for an app.
// It validates the configuration and restores the previous file if the
// reload fails, so a bad change cannot break the proxy for all apps.
func CreateAppCaddyConfig(executor *ssh.Executor, appName, domain string, port int) error {
	ui.PrintInfo(fmt.Sprintf("Updating Caddy config for %s...", appName))

	configPath := fmt.Sprintf("/etc/caddy/apps/%s.caddy", appName)

	config := fmt.Sprintf(`%s {
	reverse_proxy localhost:%d
}
`, domain, port)

	previous, hadPrevious := executor.RunSudo(fmt.Sprintf("cat %s", configPath))

	if err := executor.WriteFileSudo(configPath, config); err != nil {
		return fmt.Errorf("failed to write Caddy config: %w", err)
	}

	// Validate before reloading
	if _, err := executor.RunSudo("caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile"); err != nil {
		if hadPrevious == nil {
			_ = executor.WriteFileSudo(configPath, previous)
		} else {
			_, _ = executor.RunSudo(fmt.Sprintf("rm -f %s", configPath))
		}
		return fmt.Errorf("generated Caddy config is invalid: %w", err)
	}

	// Reload Caddy
	if err := ReloadCaddy(executor); err != nil {
		if hadPrevious == nil {
			_ = executor.WriteFileSudo(configPath, previous)
		} else {
			_, _ = executor.RunSudo(fmt.Sprintf("rm -f %s", configPath))
		}
		return err
	}

	ui.PrintSuccess("Caddy configuration updated")
	return nil
}

// RemoveAppCaddyConfig removes the Caddy config for an app
func RemoveAppCaddyConfig(executor *ssh.Executor, appName string) error {
	ui.PrintInfo(fmt.Sprintf("Removing Caddy config for %s...", appName))

	configPath := fmt.Sprintf("/etc/caddy/apps/%s.caddy", appName)

	// Remove config file
	if _, err := executor.RunSudo(fmt.Sprintf("rm -f %s", configPath)); err != nil {
		return fmt.Errorf("failed to remove Caddy config: %w", err)
	}

	// Reload Caddy
	if err := ReloadCaddy(executor); err != nil {
		return err
	}

	ui.PrintSuccess("Caddy configuration removed")
	return nil
}

// ReloadCaddy reloads the Caddy server
func ReloadCaddy(executor *ssh.Executor) error {
	// Try systemctl reload first
	if _, err := executor.RunSudo("systemctl reload caddy"); err != nil {
		// Fall back to caddy reload command
		if _, err := executor.RunSudo("caddy reload --config /etc/caddy/Caddyfile"); err != nil {
			return fmt.Errorf("failed to reload Caddy: %w", err)
		}
	}

	return nil
}
