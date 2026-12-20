package steps

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func eq[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func fakeCommand(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-cmd")
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}

func preserveFailureLog(t *testing.T) {
	t.Helper()
	old, readErr := os.ReadFile(errorLogFile)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatalf("read existing failure log: %v", readErr)
	}
	mode := os.FileMode(0640)
	if readErr == nil {
		info, err := os.Stat(errorLogFile)
		if err != nil {
			t.Fatal(err)
		}
		mode = info.Mode().Perm()
	}
	t.Cleanup(func() {
		if readErr != nil {
			_ = os.Remove(errorLogFile)
			return
		}
		_ = os.WriteFile(errorLogFile, old, mode)
		_ = os.Chmod(errorLogFile, mode)
	})
}

func TestCommandLabelMasksPassphrase(t *testing.T) {
	for _, tc := range []struct {
		name, wantLabel, wantSecrets string
		args                         []string
	}{
		{"space form", "iwctl --passphrase ******** station wlan0 connect HomeNet", "s3cr3t", []string{"--passphrase", "s3cr3t", "station", "wlan0", "connect", "HomeNet"}},
		{"equals form", "iwctl --passphrase=******** station", "equals-secret", []string{"--passphrase=equals-secret", "station"}},
		{"empty secret", "iwctl --passphrase=******** station", "", []string{"--passphrase=", "station"}},
		{"multiple secrets", "iwctl --passphrase ******** --passphrase ********", "one,two", []string{"--passphrase", "one", "--passphrase", "two"}},
		{"trailing flag", "iwctl --passphrase", "", []string{"--passphrase"}},
		{"plain", "iwctl hello world", "", []string{"hello", "world"}},
	} {
		label, secrets := commandLabel("iwctl", tc.args...)
		eq(t, tc.name+" label", label, tc.wantLabel)
		eq(t, tc.name+" secrets", strings.Join(secrets, ","), tc.wantSecrets)
	}
}

func TestRedactSecrets(t *testing.T) {
	eq(t, "redactSecrets", redactSecrets("auth failed for s3cr3t: s3cr3t", []string{"s3cr3t"}),
		"auth failed for ********: ********")
	eq(t, "redactSecrets none", redactSecrets("nothing", nil), "nothing")
}

func TestRunCmdRedactsPassphraseButKeepsArguments(t *testing.T) {
	cmdPath := fakeCommand(t, "#!/bin/sh\nprintf '%s\\n' \"$*\"\n")
	logs := captureLog(t)

	out, err := RunCmd(cmdPath, "--passphrase", "s3cr3t", "station", "wlan0", "connect", "HomeNet")
	if err != nil {
		t.Fatalf("RunCmd error = %v", err)
	}
	eq(t, "actual argv", strings.TrimSpace(out), "--passphrase s3cr3t station wlan0 connect HomeNet")
	if strings.Contains(logs.String(), "s3cr3t") || !strings.Contains(logs.String(), "--passphrase ********") {
		t.Errorf("command log redaction wrong: %q", logs.String())
	}
}

func TestRunCmdFailureRedactsAndRestrictsLog(t *testing.T) {
	preserveFailureLog(t)
	if err := os.Remove(errorLogFile); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	cmdPath := fakeCommand(t, "#!/bin/sh\necho \"failed auth with passphrase s3cr3t\" >&2\nexit 1\n")
	logs := captureLog(t)

	out, err := RunCmd(cmdPath, "--passphrase", "s3cr3t", "connect", "HomeNet")
	if err == nil {
		t.Fatal("RunCmd should fail")
	}
	if strings.Contains(err.Error(), "s3cr3t") || !strings.Contains(err.Error(), "********") {
		t.Errorf("error leak or missing mask: %v", err)
	}
	if strings.Contains(out, "s3cr3t") || strings.Contains(logs.String(), "s3cr3t") {
		t.Errorf("returned output/log leaked passphrase: out=%q log=%q", out, logs.String())
	}
	if data, readErr := os.ReadFile(errorLogFile); readErr != nil || strings.Contains(string(data), "s3cr3t") {
		t.Errorf("failure log leak/read error: %v %q", readErr, data)
	}
	if info, err := os.Stat(errorLogFile); err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("created failure log: info=%v err=%v", info, err)
	}

	// A pre-existing log with looser permissions is tightened as well.
	if err := os.Chmod(errorLogFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := RunCmd(cmdPath, "--passphrase", "s3cr3t"); err == nil {
		t.Fatal("RunCmd should fail")
	}
	if info, err := os.Stat(errorLogFile); err != nil || info.Mode().Perm() != 0640 {
		t.Errorf("existing failure log not tightened: info=%v err=%v", info, err)
	}
}

func TestRunCmdInRedactsPassphrase(t *testing.T) {
	workDir := t.TempDir()
	cmdPath := fakeCommand(t, "#!/bin/sh\necho \"failed s3cr3t\" >&2\nexit 1\n")
	logs := captureLog(t)

	_, err := RunCmdIn(workDir, cmdPath, "--passphrase=s3cr3t", "connect")
	if err == nil {
		t.Fatal("RunCmdIn should fail")
	}
	if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(logs.String(), "s3cr3t") {
		t.Errorf("RunCmdIn leaked passphrase: err=%v log=%q", err, logs.String())
	}
	if !strings.Contains(logs.String(), "(in "+workDir+")") {
		t.Errorf("RunCmdIn log missing working directory: %q", logs.String())
	}
}
