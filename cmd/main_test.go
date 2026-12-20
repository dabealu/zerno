package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zerno/internal/config"
	"zerno/internal/ui"
)

func testConfig() *config.Config {
	gov := config.DefaultCPUGovernor
	if opts := config.GovernorOptions(); len(opts) > 0 && !slices.Contains(opts, gov) {
		gov = opts[0]
	}
	return &config.Config{
		Timezone: "UTC", Hostname: "dhost", Username: "user", UserID: 1000, UserGID: 1000,
		NetDev: "enp0s3", NetDevISO: "eth0", CpuGovernor: gov, SwapSizePercent: 60,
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
	mustContain(t, out, "config", "bootstrap", "sync", "build-iso", "boot-dev", "version", "readme", "--show", "--validate")
	mustNotContain(t, out, "install-base", "install-full", "i alias", "qemu", "steam", "update-bin", "repo-pull")
	for _, args := range [][]string{{}, {"-h"}} {
		if code, out, errOut := invoke(args, "", d); code != 0 || errOut != "" || !strings.Contains(out, "available commands:") {
			t.Errorf("args %v: code=%d out=%q stderr=%q", args, code, out, errOut)
		}
	}
	code, out, errOut = invoke([]string{"bogus"}, "", d)
	mustContain(t, errOut, "unknown command", "available commands:")
	if code == 0 || out != "" {
		t.Errorf("unknown command code=%d out=%q", code, out)
	}
}

func TestConfigShowAndValidate(t *testing.T) {
	d := testDeps()
	home := setupHome(t)
	content := configJSON(t, func(c *config.Config) {
		c.WiFiEnabled, c.WiFiSSID, c.WiFiPassword = true, "HomeNet", "secret123"
	})
	path := writeConfigFile(t, home, content)
	code, out, errOut := invoke([]string{"config", "--show"}, "", d)
	if code != 0 || errOut != "" {
		t.Fatalf("show code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, `"WiFiPassword": "`+config.MaskedPassword+`"`, `"Hostname": "dhost"`)
	mustNotContain(t, out, "secret123", "zerno configuration")
	if readFile(t, path) != content {
		t.Error("--show modified config")
	}

	code, out, errOut = invoke([]string{"config", "--validate"}, "q\n", d)
	if code != 0 || errOut != "" {
		t.Fatalf("validate code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, path, "is valid")
	mustNotContain(t, out, "zerno configuration")
	if readFile(t, path) != content {
		t.Error("--validate modified config")
	}

	invalid := configJSON(t, func(c *config.Config) { c.Hostname = "" })
	writeConfigFile(t, home, invalid)
	code, out, errOut = invoke([]string{"config", "--validate"}, "q\n", d)
	mustContain(t, errOut, path, "hostname is required", "Run zerno config")
	if code == 0 || out != "" || readFile(t, path) != invalid {
		t.Errorf("invalid validate code=%d out=%q modified=%v", code, out, readFile(t, path) != invalid)
	}

	// Missing and malformed files are never prompted for, created or overwritten.
	missing := setupHome(t)
	code, out, errOut = invoke([]string{"config", "--show"}, "q\n", d)
	mustContain(t, errOut, configPath(missing), "configuration not found")
	if code == 0 || out != "" {
		t.Errorf("missing --show code=%d out=%q", code, out)
	}
	code, out, errOut = invoke([]string{"config", "--validate"}, "", d)
	mustContain(t, errOut, configPath(missing), "Run zerno config")
	if code == 0 || out != "" {
		t.Errorf("missing validate code=%d out=%q", code, out)
	}
	if _, err := os.Stat(configPath(missing)); !os.IsNotExist(err) {
		t.Errorf("missing config created: %v", err)
	}
	for _, args := range [][]string{{"config", "--show"}, {"config", "--validate"}} {
		badHome := setupHome(t)
		badPath := writeConfigFile(t, badHome, `{"Hostname":`)
		code, out, errOut := invoke(args, "q\n", d)
		mustContain(t, errOut, badPath, "invalid JSON", "manually")
		if code == 0 || out != "" || readFile(t, badPath) != `{"Hostname":` {
			t.Errorf("%v malformed code=%d out=%q modified=%v", args, code, out, readFile(t, badPath) != `{"Hostname":`)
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

	// EOF discards from a fresh missing home and must not create a file.
	emptyHome := setupHome(t)
	code, out, errOut = invoke([]string{"config"}, "", d)
	if code != 0 || errOut != "" {
		t.Fatalf("discard code=%d stderr=%q", code, errOut)
	}
	mustContain(t, out, "configuration discarded")
	if _, err := os.Stat(configPath(emptyHome)); !os.IsNotExist(err) {
		t.Errorf("discard created config: %v", err)
	}

	// Valid JSON with invalid fields opens the prompt flow; EOF leaves it
	// untouched, while correcting the field saves a valid config.
	invalidHome := setupHome(t)
	invalid := configJSON(t, func(c *config.Config) { c.Hostname = "" })
	invalidPath := writeConfigFile(t, invalidHome, invalid)
	code, out, errOut = invoke([]string{"config"}, "", d)
	if code != 0 || errOut != "" || !strings.Contains(out, "zerno configuration") || readFile(t, invalidPath) != invalid {
		t.Errorf("invalid discard code=%d stderr=%q out=%q modified=%v", code, errOut, out, readFile(t, invalidPath) != invalid)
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

	// Editor error and usage errors.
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
	for _, args := range [][]string{{"config", "--bogus"}, {"config", "--show", "extra"}} {
		if code, out, errOut := invoke(args, "", d); code != 2 || out != "" || errOut == "" {
			t.Errorf("usage args %v: code=%d out=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestInstallPreflightRejectsBeforeTasks(t *testing.T) {
	for _, cmd := range []string{"b", "bootstrap", "s", "sync"} {
		t.Run("preflight_"+cmd, func(t *testing.T) {
			d := testDeps()
			bootCalls, syncCalls := 0, 0
			d.runBootstrap = func(*config.Config) { bootCalls++ }
			d.runSync = func(*config.Config) { syncCalls++ }
			home := setupHome(t)

			check := func(name, content string, wants ...string) {
				t.Helper()
				path := configPath(home)
				if name != "missing" {
					path = writeConfigFile(t, home, content)
				}
				code, out, errOut := invoke([]string{cmd}, "", d)
				mustContain(t, errOut, path)
				mustContain(t, errOut, wants...)
				if code == 0 || out != "" {
					t.Fatalf("%s allowed command %s: code=%d out=%q", name, cmd, code, out)
				}
				if name != "missing" && readFile(t, path) != content {
					t.Errorf("%s modified file", name)
				}
				if bootCalls != 0 || syncCalls != 0 {
					t.Fatalf("%s ran tasks: b=%d s=%d", name, bootCalls, syncCalls)
				}
			}
			check("missing", "", "configuration not found", "Run zerno config")
			check("malformed", `{"broken":`, "invalid JSON", "manually")
			check("invalid", configJSON(t, func(c *config.Config) { c.Hostname = "" }),
				"hostname is required", "Run zerno config")
		})
	}

	// Diskless config is valid for common validation but rejected by bootstrap.
	home := setupHome(t)
	path := writeConfigFile(t, home, configJSON(t, nil))
	d := testDeps()
	calls := 0
	d.runBootstrap = func(*config.Config) { calls++ }
	code, out, errOut := invoke([]string{"b"}, "", d)
	mustContain(t, errOut, path, "Run zerno config", "target disk is required")
	if code == 0 || out != "" || calls != 0 {
		t.Errorf("diskless bootstrap code=%d out=%q calls=%d", code, out, calls)
	}
}

func TestInstallDispatchAndPreflightFailure(t *testing.T) {
	home := setupHome(t)
	writeConfigFile(t, home, configJSON(t, nil))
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

	for _, cmd := range []string{"b", "bootstrap"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || out != "" || errOut != "" {
			t.Fatalf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	if bootCalls != 2 || syncCalls != 0 || bootCfg == nil || bootCfg.Hostname != "dhost" {
		t.Errorf("bootstrap calls=%d sync=%d cfg=%v", bootCalls, syncCalls, bootCfg)
	}
	for _, cmd := range []string{"s", "sync"} {
		if code, out, errOut := invoke([]string{cmd}, "", d); code != 0 || out != "" || errOut != "" {
			t.Fatalf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	if syncCalls != 2 || bootCalls != 2 || syncCfg == nil || syncCfg.Hostname != "dhost" {
		t.Errorf("sync calls=%d bootstrap=%d cfg=%v", syncCalls, bootCalls, syncCfg)
	}

	// A failing preflight validator stops dispatch.
	path := configPath(home)
	for _, tc := range []struct {
		cmd, msg  string
		set       func(*deps)
		wantCalls int
	}{
		{"b", "bootstrap preflight boom", func(d *deps) {
			d.validateBootstrap = func(*config.Config) error { return errors.New("bootstrap preflight boom") }
		}, 2},
		{"s", "sync preflight boom", func(d *deps) {
			d.validateSync = func(*config.Config) error { return errors.New("sync preflight boom") }
		}, 2},
	} {
		tc.set(&d)
		code, out, errOut := invoke([]string{tc.cmd}, "", d)
		mustContain(t, errOut, tc.msg, path, "Run zerno config")
		if code == 0 || out != "" {
			t.Errorf("%s preflight failure code=%d out=%q", tc.cmd, code, out)
		}
	}
	if bootCalls != 2 || syncCalls != 2 {
		t.Errorf("install ran despite failing preflight: b=%d s=%d", bootCalls, syncCalls)
	}

	// Old command names and the former i alias are rejected without dispatch.
	for _, old := range []string{"install-base", "install-full", "i"} {
		code, out, errOut := invoke([]string{old}, "", d)
		mustContain(t, errOut, "unknown command")
		if code == 0 || out != "" {
			t.Errorf("old command %q: code=%d out=%q", old, code, out)
		}
	}
	if bootCalls != 2 || syncCalls != 2 {
		t.Errorf("old commands ran install tasks: b=%d s=%d", bootCalls, syncCalls)
	}
}

func TestMiscCommands(t *testing.T) {
	d := testDeps()
	for _, cmd := range []string{"version", "v"} {
		code, out, errOut := invoke([]string{cmd}, "", d)
		if code != 0 || errOut != "" || strings.TrimSpace(out) != version {
			t.Errorf("%s: code=%d out=%q stderr=%q", cmd, code, out, errOut)
		}
	}
	for _, cmd := range []string{"r", "readme"} {
		code, out, errOut := invoke([]string{cmd}, "", d)
		if code != 0 || errOut != "" || !strings.Contains(out, "# zerno") {
			t.Errorf("%s: code=%d out(start)=%q stderr=%q", cmd, code, out[:min(len(out), 40)], errOut)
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
		if code == 0 || errOut != "" || !strings.Contains(out, "available commands:") {
			t.Errorf("%s missing args: code=%d out=%q stderr=%q", cmd, code, out, errOut)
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
