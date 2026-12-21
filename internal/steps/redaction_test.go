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

// isolateErrorLog points TMPDIR at a fresh directory so failure logs never
// touch the real temp directory. It returns that directory.
func isolateErrorLog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return dir
}

func failureLogs(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "zerno-install-*.log"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func soleFailureLog(t *testing.T, dir string) string {
	t.Helper()
	paths := failureLogs(t, dir)
	if len(paths) != 1 {
		t.Fatalf("failure logs = %v, want exactly one", paths)
	}
	return paths[0]
}

func TestFailureLogUsesPrivateTempFile(t *testing.T) {
	dir := isolateErrorLog(t)
	path := writeFailureLog("cmd", "boom")
	if path == "" || filepath.Dir(path) != dir {
		t.Fatalf("writeFailureLog path = %q, want file in %q", path, dir)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "$ cmd") || !strings.Contains(string(data), "boom") {
		t.Errorf("failure log = %q, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("failure log mode = %v, %v, want 0600", info, err)
	}
	if second := writeFailureLog("cmd", "boom"); second == path {
		t.Errorf("writeFailureLog reused %q", path)
	}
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
	logDir := isolateErrorLog(t)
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
	logPath := soleFailureLog(t, logDir)
	if data, readErr := os.ReadFile(logPath); readErr != nil || strings.Contains(string(data), "s3cr3t") {
		t.Errorf("failure log leak/read error: %v %q", readErr, data)
	}
	if info, err := os.Stat(logPath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("created failure log: info=%v err=%v", info, err)
	}

	// Each failure gets a fresh private log, not an append to a shared file.
	if _, err := RunCmd(cmdPath, "--passphrase", "s3cr3t"); err == nil {
		t.Fatal("RunCmd should fail")
	}
	paths := failureLogs(t, logDir)
	if len(paths) != 2 || paths[0] == paths[1] {
		t.Fatalf("failure logs = %v, want two distinct files", paths)
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
			t.Errorf("failure log %s mode = %v, %v, want 0600", path, info, err)
		}
	}
}

func TestRunCmdInRedactsPassphrase(t *testing.T) {
	logDir := isolateErrorLog(t)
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
	logPath := soleFailureLog(t, logDir)
	if data, readErr := os.ReadFile(logPath); readErr != nil || strings.Contains(string(data), "s3cr3t") {
		t.Errorf("RunCmdIn failure log leaked passphrase: %q err=%v", data, readErr)
	}
}
