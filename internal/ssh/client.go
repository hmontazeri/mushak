package ssh

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Client represents an SSH client connection
type Client struct {
	config *ssh.ClientConfig
	client *ssh.Client
	host   string
	port   string
}

// Config holds SSH connection parameters
type Config struct {
	Host     string
	Port     string
	User     string
	KeyPath  string
	Password string
}

// NewClient creates a new SSH client
func NewClient(cfg Config) (*Client, error) {
	if cfg.Port == "" {
		cfg.Port = "22"
	}

	authMethods, err := getAuthMethods(cfg.KeyPath, cfg.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to get auth methods: %w", err)
	}

	sshConfig := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // TODO: Implement proper host key verification
		Timeout:         15 * time.Second,
	}

	return &Client{
		config: sshConfig,
		host:   cfg.Host,
		port:   cfg.Port,
	}, nil
}

// Connect establishes the SSH connection
func (c *Client) Connect() error {
	addr := net.JoinHostPort(c.host, c.port)
	client, err := ssh.Dial("tcp", addr, c.config)
	if err != nil {
		return fmt.Errorf("failed to dial: %w", err)
	}

	c.client = client
	return nil
}

// Close closes the SSH connection
func (c *Client) Close() error {
	if c.client != nil {
		return c.client.Close()
	}
	return nil
}

// getAuthMethods returns available SSH authentication methods
func getAuthMethods(keyPath, password string) ([]ssh.AuthMethod, error) {
	var authMethods []ssh.AuthMethod

	// Try SSH agent first
	if agentAuth := getAgentAuth(); agentAuth != nil {
		authMethods = append(authMethods, agentAuth)
	}

	// Try key-based auth
	keyCandidates := []string{}
	if keyPath != "" {
		if expanded, err := expandHome(keyPath); err == nil {
			keyPath = expanded
		}
		keyCandidates = append(keyCandidates, keyPath)
	} else {
		homeDir, err := os.UserHomeDir()
		if err == nil {
			// Prefer modern key types; fall back to RSA for older servers.
			keyCandidates = append(keyCandidates,
				filepath.Join(homeDir, ".ssh", "id_ed25519"),
				filepath.Join(homeDir, ".ssh", "id_ecdsa"),
				filepath.Join(homeDir, ".ssh", "id_rsa"),
			)
		}
	}

	for _, candidate := range keyCandidates {
		if keyAuth, err := getKeyAuth(candidate); err == nil {
			authMethods = append(authMethods, keyAuth)
			// An explicitly provided key is the only file key we should try.
			if keyPath != "" {
				break
			}
		}
	}

	// Try password auth if provided
	if password != "" {
		authMethods = append(authMethods, ssh.Password(password))
	}

	if len(authMethods) == 0 {
		return nil, fmt.Errorf("no authentication methods available")
	}

	return authMethods, nil
}

// getKeyAuth returns key-based authentication
func getKeyAuth(keyPath string) (ssh.AuthMethod, error) {
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("unable to read private key: %w", err)
	}

	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("unable to parse private key: %w", err)
	}

	return ssh.PublicKeys(signer), nil
}

// getAgentAuth returns SSH agent authentication if available
func getAgentAuth() ssh.AuthMethod {
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil
	}
	if sshAgent, err := net.Dial("unix", sock); err == nil {
		return ssh.PublicKeysCallback(agent.NewClient(sshAgent).Signers)
	}
	return nil
}

// expandHome expands a leading ~ in a path to the user's home directory.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path, err
	}
	if path == "~" {
		return home, nil
	}
	return home + path[1:], nil
}
