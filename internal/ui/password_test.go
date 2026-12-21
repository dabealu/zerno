package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installAskPass(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemd-ask-password"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestSystemPasswordPromptCommandAndIO(t *testing.T) {
	if got := trimPasswordOutput(" secret with spaces \n"); got != " secret with spaces " {
		t.Errorf("trimPasswordOutput = %q", got)
	}
	if got := trimPasswordOutput("two\n\n"); got != "two\n" {
		t.Errorf("trimPasswordOutput stripped too much: %q", got)
	}

	capture := filepath.Join(t.TempDir(), "stdin-capture")
	stderrCapture := filepath.Join(t.TempDir(), "stderr-capture")
	installAskPass(t, `#!/bin/sh
[ "$#" -eq 4 ] && [ "$1" = "--emoji=no" ] && [ "$2" = "--echo=masked" ] && [ "$3" = "--timeout=0" ] && [ "$4" = "> WiFi password [********]: " ] || exit 9
cat > "`+capture+`"
echo "stderr-prompt" >&2
printf ' space pass \n'
`)

	inPath := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(inPath, []byte("typed input\n"), 0644); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(inPath)
	if err != nil {
		t.Fatal(err)
	}
	errOut, err := os.Create(stderrCapture)
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldErr := os.Stdin, os.Stderr
	os.Stdin, os.Stderr = in, errOut
	t.Cleanup(func() {
		os.Stdin, os.Stderr = oldIn, oldErr
		in.Close()
		errOut.Close()
	})

	got, err := SystemPasswordPrompt("> WiFi password [********]: ")
	if err != nil {
		t.Fatalf("SystemPasswordPrompt error = %v", err)
	}
	if got != " space pass " {
		t.Errorf("password output = %q, want only trailing newline stripped", got)
	}
	for path, want := range map[string]string{capture: "typed input\n", stderrCapture: "stderr-prompt\n"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v, want %q", filepath.Base(path), data, err, want)
		}
	}
}

func TestSystemPasswordPromptError(t *testing.T) {
	installAskPass(t, "#!/bin/sh\necho \"helper failed\" >&2\nexit 3\n")
	_, err := SystemPasswordPrompt("> WiFi password: ")
	if err == nil || !strings.Contains(err.Error(), "systemd-ask-password") || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("SystemPasswordPrompt error = %v, want wrapped exit status", err)
	}
}
