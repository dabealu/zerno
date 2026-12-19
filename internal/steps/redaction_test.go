package steps

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandLabelMasksPassphrase(t *testing.T) {
	label, secrets := commandLabel("iwctl", "--passphrase", "s3cr3t", "station", "wlan0", "connect", "HomeNet")
	if strings.Contains(label, "s3cr3t") {
		t.Errorf("label leaked passphrase: %q", label)
	}
	want := "iwctl --passphrase ******** station wlan0 connect HomeNet"
	if label != want {
		t.Errorf("label = %q, want %q", label, want)
	}
	if len(secrets) != 1 || secrets[0] != "s3cr3t" {
		t.Errorf("secrets = %#v, want [s3cr3t]", secrets)
	}

	label, secrets = commandLabel("iwctl", "--passphrase=equals-secret", "station")
	if strings.Contains(label, "equals-secret") {
		t.Errorf("equals-form label leaked passphrase: %q", label)
	}
	if !strings.Contains(label, "--passphrase=********") {
		t.Errorf("equals-form label = %q, want masked flag", label)
	}
	if len(secrets) != 1 || secrets[0] != "equals-secret" {
		t.Errorf("equals-form secrets = %#v", secrets)
	}

	label, secrets = commandLabel("echo", "hello", "world")
	if label != "echo hello world" || len(secrets) != 0 {
		t.Errorf("plain command label = %q secrets=%#v", label, secrets)
	}
}

func TestRedactSecrets(t *testing.T) {
	got := redactSecrets("auth failed for s3cr3t: s3cr3t", []string{"s3cr3t"})
	if strings.Contains(got, "s3cr3t") {
		t.Errorf("redactSecrets leaked secret: %q", got)
	}
	if !strings.Contains(got, "auth failed for ********: ********") {
		t.Errorf("redactSecrets = %q", got)
	}
	if got := redactSecrets("nothing", nil); got != "nothing" {
		t.Errorf("redactSecrets no secrets = %q", got)
	}
}

func writeFakeCommand(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunCmdRedactsPassphraseButKeepsArguments(t *testing.T) {
	bin := t.TempDir()
	cmdPath := writeFakeCommand(t, bin, "fake-iwctl", `#!/bin/sh
printf '%s\n' "$*"
`)

	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	out, err := RunCmd(cmdPath, "--passphrase", "s3cr3t", "station", "wlan0", "connect", "HomeNet")
	if err != nil {
		t.Fatalf("RunCmd error = %v", err)
	}
	if strings.TrimSpace(out) != "--passphrase s3cr3t station wlan0 connect HomeNet" {
		t.Errorf("actual argv changed, output = %q", out)
	}
	if strings.Contains(logBuf.String(), "s3cr3t") {
		t.Errorf("command log leaked passphrase: %q", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "--passphrase ********") {
		t.Errorf("command log missing masked marker: %q", logBuf.String())
	}
}

func TestRunCmdFailureRedactsPassphraseInErrorAndLogs(t *testing.T) {
	bin := t.TempDir()
	cmdPath := writeFakeCommand(t, bin, "fake-iwctl-fail", `#!/bin/sh
echo "failed auth with passphrase s3cr3t" >&2
exit 1
`)

	oldLogFile, hadLogFile, oldLogMode := "", false, os.FileMode(0)
	if info, err := os.Stat(errorLogFile); err == nil {
		if data, readErr := os.ReadFile(errorLogFile); readErr == nil {
			oldLogFile, hadLogFile, oldLogMode = string(data), true, info.Mode().Perm()
		}
	}
	t.Cleanup(func() {
		if hadLogFile {
			os.WriteFile(errorLogFile, []byte(oldLogFile), oldLogMode)
			os.Chmod(errorLogFile, oldLogMode)
		} else {
			os.Remove(errorLogFile)
		}
	})

	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	out, err := RunCmd(cmdPath, "--passphrase", "s3cr3t", "connect", "HomeNet")
	if err == nil {
		t.Fatal("RunCmd should fail")
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("error leaked passphrase: %v", err)
	}
	if !strings.Contains(err.Error(), "********") {
		t.Errorf("error missing masked marker: %v", err)
	}
	if strings.Contains(out, "s3cr3t") {
		t.Errorf("returned output leaked passphrase: %q", out)
	}
	if strings.Contains(logBuf.String(), "s3cr3t") {
		t.Errorf("log leaked passphrase: %q", logBuf.String())
	}
	if data, readErr := os.ReadFile(errorLogFile); readErr == nil && strings.Contains(string(data), "s3cr3t") {
		t.Errorf("failure log file leaked passphrase")
	}
}

func TestRunFailureLogPermissions(t *testing.T) {
	oldData, oldMode, hadOld := []byte(nil), os.FileMode(0), false
	if info, err := os.Stat(errorLogFile); err == nil {
		data, readErr := os.ReadFile(errorLogFile)
		if readErr != nil {
			t.Fatalf("read existing failure log: %v", readErr)
		}
		oldData, oldMode, hadOld = data, info.Mode().Perm(), true
	}
	t.Cleanup(func() {
		if hadOld {
			os.WriteFile(errorLogFile, oldData, oldMode)
			os.Chmod(errorLogFile, oldMode)
		} else {
			os.Remove(errorLogFile)
		}
	})
	if err := os.Remove(errorLogFile); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove failure log: %v", err)
	}

	if err := runFailure("echo test", "boom", errors.New("exit status 1")); err == nil {
		t.Fatal("runFailure() should return an error")
	}
	info, err := os.Stat(errorLogFile)
	if err != nil {
		t.Fatalf("stat created failure log: %v", err)
	}
	if got := info.Mode().Perm(); got != 0640 {
		t.Errorf("created failure log mode = %o, want 0640", got)
	}

	// A pre-existing log with looser permissions is tightened as well.
	if err := os.Chmod(errorLogFile, 0644); err != nil {
		t.Fatalf("chmod existing failure log: %v", err)
	}
	if err := runFailure("echo test", "boom", errors.New("exit status 1")); err == nil {
		t.Fatal("runFailure() should return an error")
	}
	info, err = os.Stat(errorLogFile)
	if err != nil {
		t.Fatalf("stat existing failure log: %v", err)
	}
	if got := info.Mode().Perm(); got != 0640 {
		t.Errorf("existing failure log mode = %o, want 0640", got)
	}
}

func TestRunCmdInRedactsPassphrase(t *testing.T) {
	bin := t.TempDir()
	cmdPath := writeFakeCommand(t, bin, "fake-iwctl-in", `#!/bin/sh
echo "failed s3cr3t" >&2
exit 1
`)
	workDir := t.TempDir()

	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	_, err := RunCmdIn(workDir, cmdPath, "--passphrase=s3cr3t", "connect")
	if err == nil {
		t.Fatal("RunCmdIn should fail")
	}
	if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(logBuf.String(), "s3cr3t") {
		t.Errorf("RunCmdIn leaked passphrase: err=%v log=%q", err, logBuf.String())
	}
}
