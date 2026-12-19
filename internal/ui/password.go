package ui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// PasswordPrompt asks for a masked secret and returns it without a trailing
// newline. An empty result means the user pressed Enter (keep current).
type PasswordPrompt func(message string) (string, error)

// WiFiPasswordPromptMessage is the fixed prompt passed to systemd-ask-password.
const WiFiPasswordPromptMessage = "WiFi password (Enter to keep current):"

func trimPasswordOutput(out string) string {
	// Strip only the single trailing newline; spaces in a passphrase are data.
	return strings.TrimSuffix(out, "\n")
}

// SystemPasswordPrompt runs systemd-ask-password directly with the terminal
// attached for input and error output, capturing only standard output. Emoji
// are disabled because terminal emoji fallback is unreliable on TTYs.
func SystemPasswordPrompt(message string) (string, error) {
	cmd := exec.Command("systemd-ask-password", "--emoji=no", "--echo=masked", "--timeout=0", message)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("systemd-ask-password: %w", err)
	}
	return trimPasswordOutput(stdout.String()), nil
}
