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
	"zerno/internal/ui"
)

func testConfig() *config.Config {
	return &config.Config{
		Timezone: "UTC", Hostname: "dhost", Username: "user", UserID: 1000, UserGID: 1000,
		NetDev: "enp0s3", NetDevISO: "eth0", CpuGovernor: config.DefaultCPUGovernor, SwapSizePercent: 60,
	}
}

func configJSON(t *testing.T, mutate func(*config.Config)) string {
	t.Helper()
	cfg := testConfig()
	if mutate != nil {
		mutate(cfg)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func setupHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	return home
}

func configPath(home string) string { return filepath.Join(home, ".zerno", "parameters.json") }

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

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func savedConfig(t *testing.T, path string) config.Config {
	t.Helper()
	var cfg config.Config
	if err := json.Unmarshal([]byte(readFile(t, path)), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func testDeps() deps {
	return deps{
		archISO:           func() bool { return false },
		runEditor:         ui.RunConfig,
		validateBootstrap: func(c *config.Config) error { return c.ValidateBootstrap() },
		validateSync:      func(c *config.Config) error { return c.ValidateSync() },
		runBootstrap:      func(*config.Config) {},
		runSync:           func(*config.Config) {},
		createISO:         func() error { return nil },
		formatDevice:      func(string, string) error { return nil },
	}
}

func invoke(args []string, input string, d deps) (code int, out, errOut string) {
	var outBuf, errBuf bytes.Buffer
	code = run(args, strings.NewReader(input), &outBuf, &errBuf, d)
	return code, outBuf.String(), errBuf.String()
}

func mustContain(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %q", want, s)
		}
	}
}

func mustNotContain(t *testing.T, s string, nots ...string) {
	t.Helper()
	for _, not := range nots {
		if strings.Contains(s, not) {
			t.Errorf("unexpected %q in %q", not, s)
		}
	}
}

func TestHelpAndUnknownCommands(t *testing.T) {
	d := testDeps()
	code, out, errOut := invoke([]string{"--help"}, "", d)
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, "config", "bootstrap", "sync", "build-iso", "boot-dev", "version", "readme")
	mustNotContain(t, out, "--show", "--validate", "install-base", "install-full", "i alias", "qemu", "steam", "update-bin", "repo-pull")
	for _, args := range [][]string{{}, {"-h"}} {
		if code, out, errOut := invoke(args, "", d); code != 0 || errOut != "" || !strings.Contains(out, "available commands:") {
			t.Errorf("args %v: code=%d out=%q stderr=%q", args, code, out, errOut)
		}
	}
	for _, cmd := range []string{"bogus", "install-base", "install-full", "i"} {
		code, out, errOut := invoke([]string{cmd}, "", d)
		mustContain(t, errOut, "unknown command", "available commands:")
		if code == 0 || out != "" {
			t.Errorf("%s code=%d out=%q", cmd, code, out)
		}
	}
}

func TestConfigEditCommand(t *testing.T) {
	d := testDeps()
	home := setupHome(t)
	path := writeConfigFile(t, home, configJSON(t, func(c *config.Config) { c.WiFiPassword = "keepsecret" }))

	code, out, errOut := invoke([]string{"config"}, "newhost\n"+strings.Repeat("\n", 12), d)
	if code != 0 || errOut != "" {
		t.Fatalf("config save code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, "saved configuration to "+path, "sudo zerno sync")
	mustNotContain(t, out, "keepsecret")
	if loaded := savedConfig(t, path); loaded.Hostname != "newhost" || loaded.WiFiPassword != "keepsecret" {
		t.Errorf("saved config = host:%q pass:%q", loaded.Hostname, loaded.WiFiPassword)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0640 {
		t.Errorf("saved mode = %v err=%v, want 0640", info, err)
	}

	// ArchISO hint suggests bootstrap.
	d.archISO = func() bool { return true }
	code, out, errOut = invoke([]string{"c"}, "archhost\n"+strings.Repeat("\n", 12), d)
	if code != 0 || errOut != "" {
		t.Fatalf("archiso save code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, "zerno bootstrap")

	// EOF on a fresh missing config discards without creating a file.
	emptyHome := setupHome(t)
	code, out, errOut = invoke([]string{"config"}, "", d)
	if code != 0 || errOut != "" || !strings.Contains(out, "configuration discarded") {
		t.Fatalf("discard code=%d out=%q stderr=%q", code, out, errOut)
	}
	if _, err := os.Stat(configPath(emptyHome)); !os.IsNotExist(err) {
		t.Errorf("discard created config: %v", err)
	}

	// Invalid saved fields open the prompt; EOF leaves the file, a fix saves.
	invalidHome := setupHome(t)
	invalid := configJSON(t, func(c *config.Config) { c.Hostname = "" })
	invalidPath := writeConfigFile(t, invalidHome, invalid)
	code, out, errOut = invoke([]string{"config"}, "", d)
	if code != 0 || errOut != "" || readFile(t, invalidPath) != invalid {
		t.Errorf("invalid discard code=%d stderr=%q modified=%v", code, errOut, readFile(t, invalidPath) != invalid)
	}
	code, out, errOut = invoke([]string{"config"}, "\nfixedhost\n"+strings.Repeat("\n", 12), d)
	if code != 0 || errOut != "" {
		t.Fatalf("fix code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, "hostname is required")
	if loaded := savedConfig(t, invalidPath); loaded.Hostname != "fixedhost" {
		t.Errorf("fixed hostname = %q", loaded.Hostname)
	}

	// Malformed JSON never opens prompts or overwrites the file.
	badHome := setupHome(t)
	badPath := writeConfigFile(t, badHome, `{`)
	code, out, errOut = invoke([]string{"config"}, "s\n", d)
	mustContain(t, errOut, badPath, "invalid JSON", "manually")
	if code == 0 || out != "" || readFile(t, badPath) != `{` {
		t.Errorf("malformed edit code=%d out=%q modified=%v", code, out, readFile(t, badPath) != `{`)
	}

	// Editor errors propagate and usage errors reject extras.
	ed := testDeps()
	ed.runEditor = func(*config.Config, ui.Options) (bool, error) {
		return false, errors.New("editor boom")
	}
	errHome := setupHome(t)
	code, out, errOut = invoke([]string{"config"}, "", ed)
	mustContain(t, errOut, "configuration editor: editor boom")
	if code == 0 || out != "" {
		t.Errorf("editor error code=%d out=%q", code, out)
	}
	if _, err := os.Stat(configPath(errHome)); !os.IsNotExist(err) {
		t.Errorf("editor error created config: %v", err)
	}
	for _, args := range [][]string{
		{"config", "extra"}, {"bootstrap", "extra"}, {"sync", "extra"},
		{"build-iso", "extra"}, {"version", "extra"}, {"readme", "extra"},
	} {
		if code, out, errOut := invoke(args, "", d); code != 2 || out != "" || !strings.Contains(errOut, "usage: zerno ") {
			t.Errorf("usage args %v: code=%d out=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestInstallPreflightRejectsBeforeTasks(t *testing.T) {
	d := testDeps()
	bootCalls, syncCalls := 0, 0
	d.runBootstrap = func(*config.Config) { bootCalls++ }
	d.runSync = func(*config.Config) { syncCalls++ }
	for _, tc := range []struct {
		name, content string
		wants         []string
	}{
		{"missing", "", []string{"configuration not found", "Run zerno config"}},
		{"malformed", `{"broken":`, []string{"invalid JSON", "manually"}},
		{"invalid", configJSON(t, func(c *config.Config) { c.Hostname = "" }),
			[]string{"hostname is required", "Run zerno config"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := setupHome(t)
			path := configPath(home)
			if tc.name != "missing" {
				path = writeConfigFile(t, home, tc.content)
			}
			code, out, errOut := invoke([]string{"b"}, "", d)
			mustContain(t, errOut, path)
			mustContain(t, errOut, tc.wants...)
			if code == 0 || out != "" {
				t.Fatalf("%s allowed bootstrap: code=%d out=%q", tc.name, code, out)
			}
			if tc.name != "missing" && readFile(t, path) != tc.content {
				t.Errorf("%s modified file", tc.name)
			}
			if bootCalls != 0 || syncCalls != 0 {
				t.Fatalf("%s ran tasks: b=%d s=%d", tc.name, bootCalls, syncCalls)
			}
		})
	}

	// Diskless config is valid for common validation but rejected by bootstrap.
	home := setupHome(t)
	path := writeConfigFile(t, home, configJSON(t, nil))
	code, out, errOut := invoke([]string{"b"}, "", d)
	mustContain(t, errOut, path, "Run zerno config", "target disk is required")
	if code == 0 || out != "" || bootCalls != 0 {
		t.Errorf("diskless bootstrap code=%d out=%q calls=%d", code, out, bootCalls)
	}
}

func TestInstallDispatchAndPreflightFailure(t *testing.T) {
	home := setupHome(t)
	writeConfigFile(t, home, configJSON(t, nil))
	path := configPath(home)
	d := testDeps()
	bootCalls, syncCalls := 0, 0
	var bootCfg, syncCfg *config.Config
	validate := func(c *config.Config) error {
		if c.Hostname != "dhost" || c.NetDev != "enp0s3" {
			return errors.New("unexpected decoded config")
		}
		return nil
	}
	d.validateBootstrap, d.validateSync = validate, validate
	d.runBootstrap = func(c *config.Config) { bootCalls++; bootCfg = c }
	d.runSync = func(c *config.Config) { syncCalls++; syncCfg = c }
	for _, cmd := range []string{"b", "bootstrap", "s", "sync"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || out != "" || errOut != "" {
			t.Fatalf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	if bootCalls != 2 || syncCalls != 2 || bootCfg == nil || bootCfg.Hostname != "dhost" || syncCfg == nil || syncCfg.Hostname != "dhost" {
		t.Errorf("bootstrap calls=%d sync=%d boot=%v sync=%v", bootCalls, syncCalls, bootCfg, syncCfg)
	}

	// Failing preflight validators stop dispatch.
	d.validateBootstrap = func(*config.Config) error { return errors.New("bootstrap preflight boom") }
	code, out, errOut := invoke([]string{"b"}, "", d)
	mustContain(t, errOut, "bootstrap preflight boom", path, "Run zerno config")
	if code == 0 || out != "" {
		t.Errorf("bootstrap preflight failure code=%d out=%q", code, out)
	}
	d.validateSync = func(*config.Config) error { return errors.New("sync preflight boom") }
	code, out, errOut = invoke([]string{"s"}, "", d)
	mustContain(t, errOut, "sync preflight boom", path, "Run zerno config")
	if code == 0 || out != "" {
		t.Errorf("sync preflight failure code=%d out=%q", code, out)
	}
	if bootCalls != 2 || syncCalls != 2 {
		t.Errorf("install ran despite failing preflight: b=%d s=%d", bootCalls, syncCalls)
	}
}

func TestMiscCommands(t *testing.T) {
	d := testDeps()
	for _, cmd := range []string{"version", "v"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || errOut != "" || strings.TrimSpace(out) != version {
			t.Errorf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	for _, cmd := range []string{"r", "readme"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || errOut != "" || !strings.Contains(out, "# zerno") {
			t.Errorf("%s: code=%d stderr=%q", cmd, code, errOut)
		}
	}
	for _, cmd := range []string{"m", "build-iso"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || out != "" || errOut != "" {
			t.Errorf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	isoErr := testDeps()
	isoErr.createISO = func() error { return errors.New("iso boom") }
	code, out, errOut := invoke([]string{"m"}, "", isoErr)
	mustContain(t, errOut, "error: iso boom")
	if code == 0 || out != "" {
		t.Errorf("build-iso error code=%d out=%q", code, out)
	}

	for _, cmd := range []string{"boot-dev", "f"} {
		code, out, errOut := invoke([]string{cmd}, "", d)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: zerno boot-dev <dev> <iso>") {
			t.Errorf("%s missing args: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
		code, out, errOut = invoke([]string{cmd, "/dev/sdb", "out.iso", "extra"}, "", d)
		if code != 2 || out != "" || !strings.Contains(errOut, "usage: zerno boot-dev") {
			t.Errorf("%s extra args: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	var dev, iso string
	fd := testDeps()
	fd.formatDevice = func(d, i string) error { dev, iso = d, i; return nil }
	for _, cmd := range []string{"f", "boot-dev"} {
		dev, iso = "", ""
		if code, out, errOut := invoke([]string{cmd, "/dev/sdb", "out.iso"}, "", fd); code != 0 || out != "" || errOut != "" || dev != "/dev/sdb" || iso != "out.iso" {
			t.Errorf("%s dispatch: code=%d out=%q stderr=%q args=%q,%q", cmd, code, out, errOut, dev, iso)
		}
	}
	fdErr := testDeps()
	fdErr.formatDevice = func(string, string) error { return errors.New("format boom") }
	code, out, errOut = invoke([]string{"boot-dev", "/dev/sda", "x.iso"}, "", fdErr)
	mustContain(t, errOut, "error: format boom")
	if code == 0 || out != "" {
		t.Errorf("boot-dev error code=%d out=%q", code, out)
	}
}
