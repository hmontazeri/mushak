package ssh

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

// Executor handles remote command execution
type Executor struct {
	client *Client
}

// NewExecutor creates a new executor for the given client
func NewExecutor(client *Client) *Executor {
	return &Executor{client: client}
}

// Run executes a command and returns stdout
func (e *Executor) Run(cmd string) (string, error) {
	return e.RunWithContext(context.Background(), cmd)
}

// connectedClient returns the underlying SSH client or an error if the
// executor was not connected yet.
func (e *Executor) connectedClient() (*ssh.Client, error) {
	if e.client == nil || e.client.client == nil {
		return nil, fmt.Errorf("ssh client is not connected")
	}
	return e.client.client, nil
}

// shellQuote quotes a string for safe use in a remote shell command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RunWithContext executes a command with a context
func (e *Executor) RunWithContext(ctx context.Context, cmd string) (string, error) {
	client, err := e.connectedClient()
	if err != nil {
		return "", err
	}
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	// Run command in a goroutine to support context cancellation
	errChan := make(chan error, 1)
	go func() {
		errChan <- session.Run(cmd)
	}()

	select {
	case <-ctx.Done():
		session.Signal(ssh.SIGKILL)
		return "", ctx.Err()
	case err := <-errChan:
		if err != nil {
			return "", fmt.Errorf("command failed: %w\nstderr: %s", err, stderr.String())
		}
	}

	return stdout.String(), nil
}

// RunWithTimeout executes a command with a timeout
func (e *Executor) RunWithTimeout(cmd string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return e.RunWithContext(ctx, cmd)
}

// StreamRun executes a command and streams output to provided writers
func (e *Executor) StreamRun(cmd string, stdout, stderr io.Writer) error {
	client, err := e.connectedClient()
	if err != nil {
		return err
	}
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	session.Stdout = stdout
	session.Stderr = stderr

	if err := session.Run(cmd); err != nil {
		return fmt.Errorf("command failed: %w", err)
	}

	return nil
}

// RunSudo executes a command with sudo
func (e *Executor) RunSudo(cmd string) (string, error) {
	return e.Run("sudo " + cmd)
}

// FileExists checks if a file exists on the remote server
func (e *Executor) FileExists(path string) (bool, error) {
	_, err := e.Run(fmt.Sprintf("test -f %s", shellQuote(path)))
	if err != nil {
		// test command returns error if file doesn't exist
		return false, nil
	}
	return true, nil
}

// DirExists checks if a directory exists on the remote server
func (e *Executor) DirExists(path string) (bool, error) {
	_, err := e.Run(fmt.Sprintf("test -d %s", shellQuote(path)))
	if err != nil {
		return false, nil
	}
	return true, nil
}

// runWithStdin runs a remote command while streaming stdin to it.
func (e *Executor) runWithStdin(cmd, stdin string) error {
	client, err := e.connectedClient()
	if err != nil {
		return err
	}
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	session.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	session.Stderr = &stderr

	if err := session.Run(cmd); err != nil {
		return fmt.Errorf("command failed: %w\nstderr: %s", err, stderr.String())
	}
	return nil
}

// WriteFile writes content to a file on the remote server. The file is created
// with owner-only permissions (0600) and handles arbitrary binary/script
// content safely because the data is streamed over stdin.
func (e *Executor) WriteFile(path, content string) error {
	cmd := fmt.Sprintf("umask 077 && cat > %s", shellQuote(path))
	return e.runWithStdin(cmd, content)
}

// WriteFileSudo writes content to a file with sudo
func (e *Executor) WriteFileSudo(path, content string) error {
	cmd := fmt.Sprintf("sudo tee %s > /dev/null", shellQuote(path))
	return e.runWithStdin(cmd, content)
}

// WriteFileSecure writes a secret file (e.g. .env.prod) as the current user
// with 0600 permissions, correcting ownership if an older root-owned file
// existed before. Uses sudo for the write so it also works on servers where
// the file was previously created by root.
func (e *Executor) WriteFileSecure(path, content string) error {
	q := shellQuote(path)
	cmd := fmt.Sprintf("sudo tee %s > /dev/null && sudo chown \"$(id -un)\": %s && chmod 600 %s", q, q, q)
	return e.runWithStdin(cmd, content)
}

// RunInteractive executes a command in an interactive session
func (e *Executor) RunInteractive(cmd string, stdin io.Reader, stdout, stderr io.Writer) error {
	client, err := e.connectedClient()
	if err != nil {
		return err
	}
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}
	defer session.Close()

	session.Stdin = stdin
	session.Stdout = stdout
	session.Stderr = stderr

	// Request PTY sized to the local terminal when available
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,     // enable echoing
		ssh.TTY_OP_ISPEED: 14400, // input speed = 14.4kbaud
		ssh.TTY_OP_OSPEED: 14400, // output speed = 14.4kbaud
	}

	width, height := 80, 40
	if f, ok := stdin.(*os.File); ok {
		if w, h, err := term.GetSize(int(f.Fd())); err == nil && w > 0 && h > 0 {
			width, height = w, h
		}
	}

	if err := session.RequestPty("xterm-256color", height, width, modes); err != nil {
		return fmt.Errorf("request for pseudo terminal failed: %w", err)
	}

	if err := session.Run(cmd); err != nil {
		if _, ok := err.(*ssh.ExitMissingError); ok {
			// Usually session exits without return code if shell is terminated directly
			return nil
		}
		return fmt.Errorf("command failed: %w", err)
	}

	return nil
}
