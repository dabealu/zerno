package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemPasswordPromptCommandAndIO(t *testing.T) {
	if got := trimPasswordOutput(" secret with spaces \n"); got != " secret with spaces " {
		t.Errorf("trimPasswordOutput = %q", got)
	}
	if got := trimPasswordOutput("two\n\n"); got != "two\n" {
		t.Errorf("trimPasswordOutput should strip only one trailing newline, got %q", got)
	}

	bin := t.TempDir()
	capture := filepath.Join(bin, "stdin-capture")
	script := `#!/bin/sh
if [ "$#" -ne 4 ] || [ "$1" != "--emoji=no" ] || [ "$2" != "--echo=masked" ] || [ "$3" != "--timeout=0" ] || [ "$4" != "> WiFi password [********]: " ]; then
  echo "bad args: $@" >&2
  exit 9
fi
cat > "` + capture + `"
echo "stderr-prompt" >&2
printf ' space pass \n'
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-ask-password"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = stderrW
	t.Cleanup(func() { os.Stderr = oldStderr })

	stdinPath := filepath.Join(bin, "stdin-input")
	if err := os.WriteFile(stdinPath, []byte("typed input\n"), 0644); err != nil {
		t.Fatal(err)
	}
	stdinFile, err := os.Open(stdinPath)
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = stdinFile
	t.Cleanup(func() {
		os.Stdin = oldStdin
		stdinFile.Close()
	})

	got, err := SystemPasswordPrompt("> WiFi password [********]: ")
	stderrW.Close()
	os.Stderr = oldStderr
	stderrData := make([]byte, 256)
	n, _ := stderrR.Read(stderrData)
	stderrR.Close()

	if err != nil {
		t.Fatalf("SystemPasswordPrompt error = %v", err)
	}
	if got != " space pass " {
		t.Errorf("password output = %q, want only trailing newline stripped", got)
	}
	if string(stderrData[:n]) != "stderr-prompt\n" {
		t.Errorf("stderr not attached/forwarded: %q", stderrData[:n])
	}
	captured, err := os.ReadFile(capture)
	if err != nil || string(captured) != "typed input\n" {
		t.Errorf("stdin not attached: capture=%q err=%v", captured, err)
	}
}

func TestSystemPasswordPromptError(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
echo "helper failed" >&2
exit 3
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-ask-password"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = stderrW
	t.Cleanup(func() { os.Stderr = oldStderr })

	_, err = SystemPasswordPrompt("> WiFi password [********]: ")
	stderrW.Close()
	os.Stderr = oldStderr
	stderrR.Close()
	if err == nil || !strings.Contains(err.Error(), "systemd-ask-password") || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("SystemPasswordPrompt error = %v, want wrapped exit status", err)
	}
}
