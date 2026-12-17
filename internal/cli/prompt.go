package cli

import (
	"fmt"
	"os"

	"github.com/hmontazeri/mushak/internal/utils"
	"golang.org/x/term"
)

// confirmPrompt asks for confirmation, honouring the global --yes flag.
// With --no-input or in non-interactive environments it returns a clear error
// instead of hanging.
func confirmPrompt(message string) (bool, error) {
	if globalYes {
		return true, nil
	}
	if globalNoInput || !term.IsTerminal(int(os.Stdin.Fd())) {
		return false, fmt.Errorf("confirmation required but input is disabled; re-run with --yes")
	}
	return utils.Confirm(message)
}

// isInteractive reports whether the CLI is attached to a terminal.
func isInteractive() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}
