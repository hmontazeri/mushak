package utils

import (
	"errors"
	"strings"

	"github.com/manifoldco/promptui"
)

// ConfirmDanger prompts the user to confirm a dangerous action
func ConfirmDanger(message, confirmText string) (bool, error) {
	prompt := promptui.Prompt{
		Label: message,
	}

	result, err := prompt.Run()
	if err != nil {
		return false, err
	}

	return strings.TrimSpace(result) == confirmText, nil
}

// Confirm prompts the user for yes/no confirmation
func Confirm(message string) (bool, error) {
	prompt := promptui.Prompt{
		Label:     message,
		IsConfirm: true,
	}

	result, err := prompt.Run()
	if err != nil {
		// promptui returns an error for "no" responses
		return false, nil
	}

	return strings.ToLower(result) == "y" || strings.ToLower(result) == "yes", nil
}

// PromptString prompts the user for a string input
func PromptString(label, defaultValue string) (string, error) {
	prompt := promptui.Prompt{
		Label:   label,
		Default: defaultValue,
	}

	result, err := prompt.Run()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(result), nil
}

// Select prompts the user to select one item from a list. It returns -1 when
// the selection was cancelled (Ctrl+C/EOF).
func Select(label string, items []string, size int) (int, error) {
	if size <= 0 || size > len(items) {
		size = len(items)
	}
	if size > 15 {
		size = 15
	}

	prompt := promptui.Select{
		Label:        label,
		Items:        items,
		Size:         size,
		HideSelected: true,
	}

	idx, _, err := prompt.Run()
	if err != nil {
		if errors.Is(err, promptui.ErrInterrupt) || errors.Is(err, promptui.ErrEOF) {
			return -1, nil
		}
		return -1, err
	}
	return idx, nil
}
