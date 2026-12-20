package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zerno/internal/config"
)

func invoke(args []string, input string) (code int, out, errOut string) {
	var outBuf, errBuf bytes.Buffer
	code = run(args, strings.NewReader(input), &outBuf, &errBuf)
	return code, outBuf.String(), errBuf.String()
}

func setupHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	return home
}

func configPath(home string) string {
	return filepath.Join(home, ".zerno", "parameters.json")
}

func writeConfigFile(t *testing.T, home, content string) string {
	t.Helper()
	path := configPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

const validJSON = `{
  "BlockDevice": "",
  "PartNum": 0,
  "PartNumPrefix": "",
  "Timezone": "UTC",
  "Hostname": "dhost",
  "Username": "user",
  "UserID": 1000,
  "UserGID": 1000,
  "NetDev": "enp0s3",
  "NetDevISO": "eth0",
  "WiFiEnabled": false,
  "WiFiSSID": "",
  "WiFiPassword": "",
  "SecureBoot": false,
  "CpuGovernor": "powersave",
  "VoiceToText": "",
  "Steam": false,
  "Qemu": false,
  "DnsServers": null,
  "SwapSizePercent": 60
}`

func TestPrintHelp(t *testing.T) {
	code, out, errOut := invoke([]string{"--help"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"config", "bootstrap", "sync", "build-iso", "boot-dev", "version", "readme", "--show", "--validate"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q", want)
		}
	}
	for _, old := range []string{"install-base", "install-full", "i alias"} {
		if strings.Contains(out, old) {
			t.Errorf("help still advertises old command/alias %q", old)
		}
	}
	for _, removed := range []string{"qemu", "steam", "update-bin", "repo-pull"} {
		if strings.Contains(out, removed) {
			t.Errorf("help lists removed command %q", removed)
		}
	}

	// no args and -h behave like --help
	for _, args := range [][]string{{}, {"-h"}} {
		if code, out, _ := invoke(args, ""); code != 0 || !strings.Contains(out, "available commands:") {
			t.Errorf("args %v: code=%d out=%q", args, code, out)
		}
	}

	code, _, errOut = invoke([]string{"bogus"}, "")
	if code == 0 || !strings.Contains(errOut, "unknown command") {
		t.Errorf("unknown command: code=%d stderr=%q", code, errOut)
	}
}

func TestConfigShowMasksPasswordAndNeverWrites(t *testing.T) {
	home := setupHome(t)
	content := strings.Replace(validJSON, `"WiFiEnabled": false`, `"WiFiEnabled": true`, 1)
	content = strings.Replace(content, `"WiFiSSID": ""`, `"WiFiSSID": "HomeNet"`, 1)
	content = strings.Replace(content, `"WiFiPassword": ""`, `"WiFiPassword": "secret123"`, 1)
	path := writeConfigFile(t, home, content)

	code, out, errOut := invoke([]string{"config", "--show"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("show code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, "secret123") {
		t.Errorf("--show leaked password: %s", out)
	}
	if !strings.Contains(out, `"WiFiPassword": "********"`) {
		t.Errorf("--show missing fixed mask: %s", out)
	}
	if !strings.Contains(out, `"Hostname": "dhost"`) {
		t.Errorf("--show missing decoded fields: %s", out)
	}
	if strings.Contains(out, "zerno configuration") {
		t.Error("--show opened the editor")
	}
	got, _ := os.ReadFile(path)
	if string(got) != content {
		t.Errorf("--show modified config")
	}

	// --show never prompts for a missing file and never creates it.
	missingHome := setupHome(t)
	code, out, errOut = invoke([]string{"config", "--show"}, "q\n")
	if code == 0 || out != "" {
		t.Errorf("missing --show code=%d out=%q", code, out)
	}
	if !strings.Contains(errOut, configPath(missingHome)) || !strings.Contains(errOut, "configuration not found") {
		t.Errorf("missing --show stderr = %q", errOut)
	}
	if _, err := os.Stat(configPath(missingHome)); !os.IsNotExist(err) {
		t.Errorf("--show created config: %v", err)
	}
}

func TestConfigShowMalformedPreservesFile(t *testing.T) {
	home := setupHome(t)
	path := writeConfigFile(t, home, `{"Hostname":`)
	code, out, errOut := invoke([]string{"config", "--show"}, "q\n")
	if code == 0 || out != "" {
		t.Fatalf("malformed --show code=%d out=%q", code, out)
	}
	if !strings.Contains(errOut, path) || !strings.Contains(errOut, "invalid JSON") || !strings.Contains(errOut, "manually") {
		t.Errorf("malformed --show stderr = %q", errOut)
	}
	got, _ := os.ReadFile(path)
	if string(got) != `{"Hostname":` {
		t.Errorf("malformed file overwritten: %q", got)
	}
}

func TestConfigValidateCommonOnly(t *testing.T) {
	home := setupHome(t)
	path := writeConfigFile(t, home, validJSON)

	code, out, errOut := invoke([]string{"config", "--validate"}, "q\n")
	if code != 0 || errOut != "" {
		t.Fatalf("validate code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, path) || !strings.Contains(out, "is valid") {
		t.Errorf("validate output = %q", out)
	}
	if strings.Contains(out, "zerno configuration") {
		t.Error("--validate opened editor")
	}
	got, _ := os.ReadFile(path)
	if string(got) != validJSON {
		t.Error("--validate modified config")
	}

	invalid := strings.Replace(validJSON, `"Hostname": "dhost"`, `"Hostname": ""`, 1)
	writeConfigFile(t, home, invalid)
	code, out, errOut = invoke([]string{"config", "--validate"}, "q\n")
	if code == 0 || out != "" {
		t.Fatalf("invalid validate code=%d out=%q", code, out)
	}
	for _, want := range []string{path, "hostname is required", "Run zerno config"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("invalid validate stderr missing %q: %q", want, errOut)
		}
	}
	got, _ = os.ReadFile(path)
	if string(got) != invalid {
		t.Error("invalid --validate modified config")
	}

	missingHome := setupHome(t)
	code, _, errOut = invoke([]string{"config", "--validate"}, "")
	if code == 0 || !strings.Contains(errOut, configPath(missingHome)) || !strings.Contains(errOut, "Run zerno config") {
		t.Errorf("missing validate code=%d stderr=%q", code, errOut)
	}
	if _, err := os.Stat(configPath(missingHome)); !os.IsNotExist(err) {
		t.Errorf("--validate created config: %v", err)
	}
}

func TestConfigEditSaveAndDiscard(t *testing.T) {
	oldArchISO := archISO
	t.Cleanup(func() { archISO = oldArchISO })
	archISO = func() bool { return false }

	home := setupHome(t)
	content := strings.Replace(validJSON, `"WiFiPassword": ""`, `"WiFiPassword": "keepsecret"`, 1)
	path := writeConfigFile(t, home, content)

	code, out, errOut := invoke([]string{"config"}, "newhost\n"+strings.Repeat("\n", 12))
	if code != 0 || errOut != "" {
		t.Fatalf("config save code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "saved configuration to "+path) {
		t.Errorf("save output missing saved path: %s", out)
	}
	if !strings.Contains(out, "sudo zerno sync") {
		t.Errorf("installed-system save hint missing: %s", out)
	}
	if strings.Contains(out, "keepsecret") {
		t.Errorf("config output leaked password: %s", out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded config.Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatalf("decode saved config: %v", err)
	}
	if loaded.Hostname != "newhost" || loaded.WiFiPassword != "keepsecret" {
		t.Errorf("saved config = host:%q pass:%q", loaded.Hostname, loaded.WiFiPassword)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0640 {
		t.Errorf("saved mode = %o, want 0640", info.Mode().Perm())
	}

	// ArchISO hint suggests bootstrap.
	oldArchISO = archISO
	archISO = func() bool { return true }
	t.Cleanup(func() { archISO = oldArchISO })
	code, out, errOut = invoke([]string{"c"}, "archhost\n"+strings.Repeat("\n", 12))
	if code != 0 || errOut != "" {
		t.Fatalf("archiso save code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "zerno bootstrap") {
		t.Errorf("ArchISO save hint missing: %s", out)
	}

	// EOF discards from a fresh missing home and must not create a file.
	missingHome := setupHome(t)
	code, out, errOut = invoke([]string{"config"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("discard code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "configuration discarded") {
		t.Errorf("discard message missing: %s", out)
	}
	if _, err := os.Stat(configPath(missingHome)); !os.IsNotExist(err) {
		t.Errorf("discard created config: %v", err)
	}

	// Valid JSON with invalid fields opens the prompt flow; EOF leaves it
	// untouched, while correcting the field saves a valid config.
	home = setupHome(t)
	invalid := strings.Replace(validJSON, `"Hostname": "dhost"`, `"Hostname": ""`, 1)
	invalidPath := writeConfigFile(t, home, invalid)
	code, out, errOut = invoke([]string{"config"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("invalid-fields discard code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "zerno configuration") {
		t.Errorf("prompt flow did not open for invalid fields: %s", out)
	}
	got, _ := os.ReadFile(invalidPath)
	if string(got) != invalid {
		t.Error("discard modified invalid-fields config")
	}

	code, out, errOut = invoke([]string{"config"}, "\nfixedhost\n"+strings.Repeat("\n", 12))
	if code != 0 || errOut != "" {
		t.Fatalf("invalid-fields fix code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "hostname is required") {
		t.Errorf("invalid current value error missing: %s", out)
	}
	got, _ = os.ReadFile(invalidPath)
	if err := json.Unmarshal(got, &loaded); err != nil {
		t.Fatalf("decode fixed config: %v", err)
	}
	if loaded.Hostname != "fixedhost" {
		t.Errorf("hostname = %q, want fixedhost", loaded.Hostname)
	}

	// Malformed JSON never opens the prompts and never overwrites the file.
	home = setupHome(t)
	malformedPath := writeConfigFile(t, home, `{`)
	code, out, errOut = invoke([]string{"config"}, "s\n")
	if code == 0 || out != "" {
		t.Fatalf("malformed edit code=%d out=%q", code, out)
	}
	if !strings.Contains(errOut, malformedPath) || !strings.Contains(errOut, "invalid JSON") || !strings.Contains(errOut, "manually") {
		t.Errorf("malformed edit stderr = %q", errOut)
	}
	got, _ = os.ReadFile(malformedPath)
	if string(got) != `{` {
		t.Errorf("malformed edit modified file: %q", got)
	}
}

func TestConfigCommandUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"config", "--bogus"},
		{"config", "--show", "extra"},
	} {
		code, _, errOut := invoke(args, "")
		if code == 0 || errOut == "" {
			t.Errorf("args %v: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func stubInstallHooks(t *testing.T) (bootstrapCalls, syncCalls *int, lastBootstrap, lastSync **config.Config) {
	t.Helper()
	var bCount, sCount int
	var bCfg, sCfg *config.Config
	oldBootstrap, oldSync := runBootstrap, runSync
	oldValidateBootstrap, oldValidateSync := validateBootstrap, validateSync
	t.Cleanup(func() {
		runBootstrap, runSync = oldBootstrap, oldSync
		validateBootstrap, validateSync = oldValidateBootstrap, oldValidateSync
	})
	runBootstrap = func(cfg *config.Config) {
		bCount++
		bCfg = cfg
	}
	runSync = func(cfg *config.Config) {
		sCount++
		sCfg = cfg
	}
	return &bCount, &sCount, &bCfg, &sCfg
}

func TestInstallPreflightRejectsMissingMalformedInvalidBeforeTasks(t *testing.T) {
	bCount, sCount, _, _ := stubInstallHooks(t)

	for _, cmd := range []string{"b", "bootstrap", "s", "sync"} {
		t.Run("missing_"+cmd, func(t *testing.T) {
			home := setupHome(t)
			code, _, errOut := invoke([]string{cmd}, "")
			if code == 0 {
				t.Fatalf("missing config allowed command %s", cmd)
			}
			for _, want := range []string{configPath(home), "configuration not found", "Run zerno config"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr missing %q: %q", want, errOut)
				}
			}
			if *bCount != 0 || *sCount != 0 {
				t.Fatalf("task started despite missing config: b=%d s=%d", *bCount, *sCount)
			}

			// malformed JSON rejected and preserved
			path := writeConfigFile(t, home, `{"broken":`)
			code, _, errOut = invoke([]string{cmd}, "")
			if code == 0 {
				t.Fatalf("malformed config allowed command %s", cmd)
			}
			for _, want := range []string{path, "invalid JSON", "manually"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("malformed stderr missing %q: %q", want, errOut)
				}
			}
			data, _ := os.ReadFile(path)
			if string(data) != `{"broken":` {
				t.Errorf("malformed config modified")
			}
			if *bCount != 0 || *sCount != 0 {
				t.Fatalf("task started despite malformed config: b=%d s=%d", *bCount, *sCount)
			}

			// invalid common field rejected before tasks
			invalid := strings.Replace(validJSON, `"Hostname": "dhost"`, `"Hostname": ""`, 1)
			writeConfigFile(t, home, invalid)
			code, _, errOut = invoke([]string{cmd}, "")
			if code == 0 {
				t.Fatalf("invalid config allowed command %s", cmd)
			}
			for _, want := range []string{path, "hostname is required", "Run zerno config"} {
				if !strings.Contains(errOut, want) {
					t.Errorf("invalid stderr missing %q: %q", want, errOut)
				}
			}
			if *bCount != 0 || *sCount != 0 {
				t.Fatalf("task started despite invalid config: b=%d s=%d", *bCount, *sCount)
			}
			got, _ := os.ReadFile(path)
			if string(got) != invalid {
				t.Errorf("invalid config modified before preflight failure")
			}
		})
	}
}

func TestInstallPreflightEnvironmentChecks(t *testing.T) {
	bCount, sCount, _, _ := stubInstallHooks(t)

	// Diskless config is valid for common validation but rejected by bootstrap.
	home := setupHome(t)
	path := writeConfigFile(t, home, validJSON)
	oldBootstrapValidate := validateBootstrap
	t.Cleanup(func() { validateBootstrap = oldBootstrapValidate })
	validateBootstrap = func(cfg *config.Config) error { return cfg.ValidateBootstrap() }
	// On non-root test environments ValidateBootstrap fails root too; if tests
	// ever run as root, UEFI/disk checks still fail because disk is empty.
	code, _, errOut := invoke([]string{"b"}, "")
	if code == 0 {
		t.Fatalf("diskless bootstrap allowed")
	}
	if !strings.Contains(errOut, path) || !strings.Contains(errOut, "Run zerno config") {
		t.Errorf("bootstrap preflight stderr = %q", errOut)
	}
	if !strings.Contains(errOut, "target disk is required") && !strings.Contains(errOut, "requires root") {
		t.Errorf("bootstrap preflight stderr missing reason: %q", errOut)
	}
	if *bCount != 0 || *sCount != 0 {
		t.Errorf("task started despite bootstrap preflight failure")
	}

	// A failing preflight validator stops dispatch.
	validateBootstrap = func(*config.Config) error { return errors.New("preflight boom") }
	code, _, errOut = invoke([]string{"b"}, "")
	if code == 0 || !strings.Contains(errOut, "preflight boom") || !strings.Contains(errOut, "Run zerno config") {
		t.Errorf("preflight error code=%d stderr=%q", code, errOut)
	}
	if *bCount != 0 {
		t.Errorf("bootstrap task ran despite failing preflight")
	}
}

func TestInstallDispatchAfterValidation(t *testing.T) {
	bCount, sCount, bCfg, sCfg := stubInstallHooks(t)

	oldBootstrapValidate, oldSyncValidate := validateBootstrap, validateSync
	t.Cleanup(func() {
		validateBootstrap, validateSync = oldBootstrapValidate, oldSyncValidate
	})
	validateBootstrap = func(cfg *config.Config) error {
		if cfg.Hostname != "dhost" || cfg.NetDev != "enp0s3" {
			return errors.New("unexpected decoded config")
		}
		return nil
	}
	validateSync = validateBootstrap

	home := setupHome(t)
	writeConfigFile(t, home, validJSON)

	for _, cmd := range []string{"b", "bootstrap"} {
		code, _, errOut := invoke([]string{cmd}, "")
		if code != 0 || errOut != "" {
			t.Fatalf("%s: code=%d stderr=%q", cmd, code, errOut)
		}
	}
	if *bCount != 2 || *sCount != 0 || *bCfg == nil || (*bCfg).Hostname != "dhost" {
		t.Errorf("bootstrap calls=%d sync=%d cfg=%v", *bCount, *sCount, *bCfg)
	}

	for _, cmd := range []string{"s", "sync"} {
		code, _, errOut := invoke([]string{cmd}, "")
		if code != 0 || errOut != "" {
			t.Fatalf("%s: code=%d stderr=%q", cmd, code, errOut)
		}
	}
	if *sCount != 2 || *bCount != 2 || *sCfg == nil || (*sCfg).Hostname != "dhost" {
		t.Errorf("sync calls=%d bootstrap=%d cfg=%v", *sCount, *bCount, *sCfg)
	}

	// Old command names and the former i alias are no longer accepted.
	for _, old := range []string{"install-base", "install-full", "i"} {
		code, out, errOut := invoke([]string{old}, "")
		if code == 0 || out != "" || !strings.Contains(errOut, "unknown command") {
			t.Errorf("old command %q: code=%d out=%q stderr=%q", old, code, out, errOut)
		}
	}
	if *bCount != 2 || *sCount != 2 {
		t.Errorf("old command ran install tasks: b=%d s=%d", *bCount, *sCount)
	}
}

func TestVersionReadmeAndBootDevArgCheck(t *testing.T) {
	code, out, errOut := invoke([]string{"version"}, "")
	if code != 0 || errOut != "" || strings.TrimSpace(out) != version {
		t.Errorf("version code=%d out=%q stderr=%q", code, out, errOut)
	}
	code, out, errOut = invoke([]string{"r"}, "")
	if code != 0 || errOut != "" || !strings.Contains(out, "# zerno") {
		t.Errorf("readme code=%d out starts=%q stderr=%q", code, out[:min(len(out), 40)], errOut)
	}
	code, out, errOut = invoke([]string{"boot-dev"}, "")
	if code == 0 || errOut != "" || !strings.Contains(out, "available commands:") {
		t.Errorf("boot-dev missing args code=%d out=%q stderr=%q", code, out, errOut)
	}
}
