package cli

import (
	"fmt"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/hooks"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ssh"
)

// sshConfigFromDeploy builds an SSH config from the stored deployment config,
// preserving custom port and key path.
func sshConfigFromDeploy(cfg *config.DeployConfig) ssh.Config {
	return ssh.Config{
		Host:    cfg.Host,
		User:    cfg.User,
		Port:    cfg.Port,
		KeyPath: cfg.KeyPath,
	}
}

// connectDeploy connects to the server described by cfg. Caller must Close().
func connectDeploy(cfg *config.DeployConfig) (*ssh.Client, *ssh.Executor, error) {
	client, err := ssh.NewClient(sshConfigFromDeploy(cfg))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create SSH client: %w", err)
	}
	if err := client.Connect(); err != nil {
		client.Close()
		return nil, nil, fmt.Errorf("failed to connect to server: %w", err)
	}
	return client, ssh.NewExecutor(client), nil
}

// resolveHookSettings resolves configuration with the priority:
// deploy config overrides > mushak.yaml > defaults.
func resolveHookSettings(cfg *config.DeployConfig, appCfg *config.AppConfig) (internalPort int, healthPath string, healthTimeout int) {
	if appCfg != nil {
		internalPort = appCfg.InternalPort
		healthPath = appCfg.HealthPath
		healthTimeout = appCfg.HealthTimeout
	}
	if cfg != nil {
		if cfg.InternalPort > 0 {
			internalPort = cfg.InternalPort
		}
		if cfg.HealthPath != "" {
			healthPath = cfg.HealthPath
		}
		if cfg.HealthTimeout > 0 {
			healthTimeout = cfg.HealthTimeout
		}
	}
	return internalPort, healthPath, healthTimeout
}

// installHook generates and installs the post-receive hook using an existing
// executor, avoiding an extra SSH connection.
func installHook(executor *ssh.Executor, cfg *config.DeployConfig, appCfg *config.AppConfig, noCache bool) error {
	internalPort, healthPath, healthTimeout := resolveHookSettings(cfg, appCfg)
	hookScript := hooks.GeneratePostReceiveHook(cfg.AppName, cfg.Domain, cfg.Branch, noCache, internalPort, healthPath, healthTimeout)
	return server.InstallPostReceiveHook(executor, cfg.AppName, hookScript)
}
