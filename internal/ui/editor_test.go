package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zerno/internal/config"
)

func eq[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func eqSlice[T comparable](t *testing.T, name string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func testGovernors() []string {
	if opts := config.GovernorOptions(); len(opts) > 0 {
		return opts
	}
	return []string{"powersave"}
}

func testDetection() detection {
	opts := testGovernors()
	return detection{
		lookupUserIDs:           func(string) (int, int, bool) { return 0, 0, false },
		recommendedSwapPercent:  func() (int, error) { return 60, nil },
		listDisks:               func() ([]config.DiskInfo, error) { return nil, nil },
		listNetworkInterfaces:   func() ([]string, error) { return nil, nil },
		resolvePersistentNetDev: func(dev string) (string, error) { return dev, nil },
		governorOptions:         func() []string { return opts },
	}
}

func validDraft() *config.Config {
	return &config.Config{
		Hostname: "oldhost", Username: "user", UserID: 1000, UserGID: 1000,
		Timezone: "UTC", NetDev: "enp0s3", NetDevISO: "eth0",
		CpuGovernor: testGovernors()[0], SwapSizePercent: 60,
		DnsServers: slices.Clone(config.DNSServersDefault),
	}
}

func inputLines(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func prompterFor(input string, det detection, pw PasswordPrompt) (*prompter, *bytes.Buffer) {
	var out bytes.Buffer
	if pw == nil {
		pw = func(string) (string, error) { return "", nil }
	}
	p := newPrompter(strings.NewReader(input), &out, pw, det)
	p.color = false // keep prompt assertions plain regardless of TERM
	return p, &out
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func prompt(t *testing.T, input string, det detection, pw PasswordPrompt, fn func(*prompter, *config.Config) error, cfg *config.Config) string {
	t.Helper()
	p, out := prompterFor(input, det, pw)
	if err := fn(p, cfg); err != nil {
		t.Fatalf("prompt failed: %v (out=%s)", err, out.String())
	}
	return out.String()
}

func runFlow(t *testing.T, draft *config.Config, path, input string, pw PasswordPrompt, det *detection) (saved bool, err error, out string) {
	t.Helper()
	t.Setenv("NO_COLOR", "1")
	if pw == nil {
		pw = func(string) (string, error) { return "", nil }
	}
	if det == nil {
		d := testDetection()
		det = &d
	}
	var buf bytes.Buffer
	saved, err = RunConfig(draft, Options{In: strings.NewReader(input), Out: &buf, Path: path, PasswordPrompt: pw, detect: det})
	return saved, err, buf.String()
}

func loadConfig(t *testing.T, path string) *config.Config {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved config %s: %v", path, err)
	}
	var cfg config.Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode saved config %s: %v", path, err)
	}
	return &cfg
}

func mustContain(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if want != "" && !strings.Contains(s, want) {
			t.Errorf("output missing %q: %s", want, s)
		}
	}
}

func mustNotContain(t *testing.T, s string, nots ...string) {
	t.Helper()
	for _, not := range nots {
		if not != "" && strings.Contains(s, not) {
			t.Errorf("output leaked %q: %s", not, s)
		}
	}
}

func TestRunConfigEditAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
	draft := validDraft()
	draft.WiFiPassword = "keepsecret"
	input := inputLines(
		"newhost", "", "", "", // Hostname, Username, Timezone, Target disk
		"0", "y", "", // Swap (disabled), Secure Boot, Interface
		"", "", "", // DNS, CPU governor, Voice dictation
		"y", "", "", // Steam, QEMU/KVM, Confirm save
	)
	saved, err, out := runFlow(t, draft, path, input, nil, nil)
	if err != nil || !saved {
		t.Fatalf("saved=%v err=%v out=%s", saved, err, out)
	}
	loaded := loadConfig(t, path)
	if loaded.Hostname != "newhost" || loaded.SwapSizePercent != 0 || !loaded.SecureBoot ||
		!loaded.Steam || loaded.Qemu || loaded.WiFiPassword != "keepsecret" {
		t.Errorf("saved config = %+v", loaded)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0640 {
		t.Errorf("saved mode = %v err=%v, want 0640", info, err)
	}
	mustContain(t, out, "zerno configuration", "recommended 60", "Configuration to save",
		`"WiFiPassword": "`+config.MaskedPassword+`"`, "Save this configuration?")
	mustNotContain(t, out, "keepsecret")
}

func TestRunConfigCancelDiscardAndErrors(t *testing.T) {
	t.Run("confirmation cancel", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.WiFiPassword = "topsecret"
		saved, err, out := runFlow(t, draft, path, strings.Repeat("\n", 12)+"n\n", nil, nil)
		if err != nil || saved {
			t.Fatalf("saved=%v err=%v out=%s", saved, err, out)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("cancelled confirmation created config: %v", statErr)
		}
		mustContain(t, out, "Configuration to save", "Save this configuration?", config.MaskedPassword)
		mustNotContain(t, out, "topsecret", "Esc")
	})

	t.Run("EOF discards without writing", func(t *testing.T) {
		old := `{"Hostname":"keep"}`
		for _, tc := range []struct{ name, content, input string }{
			{"existing unchanged", old, "changed\n"},
			{"missing not created", "", ""},
		} {
			path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
			if tc.content != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tc.content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			draft := validDraft()
			saved, err, out := runFlow(t, draft, path, tc.input, nil, nil)
			if err != nil || saved {
				t.Fatalf("%s: saved=%v err=%v out=%s", tc.name, saved, err, out)
			}
			mustContain(t, out, "zerno configuration")
			got, readErr := os.ReadFile(path)
			if tc.content == "" {
				if !os.IsNotExist(readErr) {
					t.Errorf("%s: EOF created config: %v", tc.name, readErr)
				}
			} else if readErr != nil || string(got) != tc.content {
				t.Errorf("%s: modified file %q err=%v", tc.name, got, readErr)
			}
			if tc.input != "" {
				eq(t, "draft hostname", draft.Hostname, "changed")
			}
		}
	})

	t.Run("read error returns error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		var out bytes.Buffer
		det := testDetection()
		saved, err := RunConfig(validDraft(), Options{In: errReader{}, Out: &out, Path: path, detect: &det})
		if err == nil || saved {
			t.Fatalf("saved=%v err=%v", saved, err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("read error created config: %v", statErr)
		}
	})

	t.Run("password prompt failure aborts without saving", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.NetDevISO, draft.NetDev = "wlan0", "wlp2s0"
		draft.WiFiEnabled, draft.WiFiSSID, draft.WiFiPassword = true, "HomeNet", "keepsecret"
		pw := func(string) (string, error) { return "", errors.New("ask-password failed") }
		saved, err, out := runFlow(t, draft, path, strings.Repeat("\n", 8), pw, nil)
		if err == nil || saved || !strings.Contains(err.Error(), "ask-password failed") {
			t.Fatalf("saved=%v err=%v out=%s", saved, err, out)
		}
		if cfg := draft; cfg.WiFiPassword != "keepsecret" {
			t.Errorf("password modified: %q", cfg.WiFiPassword)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("password failure created config: %v", statErr)
		}
		mustContain(t, out, "WiFi SSID")
		mustNotContain(t, out, "Configuration to save", "keepsecret")
	})

	t.Run("save failure returns error", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		saved, err, _ := runFlow(t, validDraft(), filepath.Join(blocker, "parameters.json"), strings.Repeat("\n", 13), nil, nil)
		if err == nil || saved || !strings.Contains(err.Error(), "save configuration") {
			t.Fatalf("saved=%v err=%v", saved, err)
		}
	})

	if saved, err := RunConfig(nil, Options{}); err == nil || saved {
		t.Errorf("RunConfig(nil) = %v, %v", saved, err)
	}

	for _, tc := range []struct {
		name, input string
		want        bool
	}{
		{"enter", "\n", true}, {"yes", "yes\n", true},
		{"no", "n\n", false}, {"no word", "no\n", false},
		{"retry", "wat\n\n", true}, {"invalid then cancel", "wat\nn\n", false},
		{"eof cancels", "", false},
	} {
		p, out := prompterFor(tc.input, testDetection(), nil)
		got, err := p.confirm("confirm: ")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		eq(t, tc.name, got, tc.want)
		mustContain(t, out.String(), "> confirm: ")
		if tc.name == "retry" {
			mustContain(t, out.String(), "enter or y to save, n to cancel")
		}
	}

	p := &prompter{}
	eq(t, "plain prompt", p.promptLabel("Hostname", "oldhost", ""), "> Hostname [oldhost]: ")
	p.color = true
	eq(t, "colored prompt", p.promptLabel("Hostname", "oldhost", ""),
		ansiPrompt+">"+ansiReset+" Hostname "+ansiValue+"[oldhost]"+ansiReset+": ")
	eq(t, "colored marker", p.marker(), ansiPrompt+">"+ansiReset)

	unsetEnv(t, "NO_COLOR")
	t.Setenv("TERM", "xterm-256color")
	eq(t, "color enabled", colorEnabled(), true)
	t.Setenv("TERM", "dumb")
	eq(t, "color dumb term", colorEnabled(), false)
	t.Setenv("TERM", "")
	eq(t, "color empty term", colorEnabled(), false)
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	eq(t, "color NO_COLOR", colorEnabled(), false)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("input failure") }

func TestRunConfigNewDraftDiskWiFi(t *testing.T) {
	det := testDetection()
	det.recommendedSwapPercent = func() (int, error) { return 100, nil }
	det.listDisks = func() ([]config.DiskInfo, error) {
		return []config.DiskInfo{{Name: "nvme0n1", Size: "1T", Model: "Samsung SSD"}}, nil
	}
	det.listNetworkInterfaces = func() ([]string, error) { return []string{"wlan0"}, nil }
	det.resolvePersistentNetDev = func(dev string) (string, error) {
		if dev == "wlan0" {
			return "wlp2s0", nil
		}
		return "", errors.New("unexpected interface")
	}

	path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
	draft := config.NewDraft()
	draft.SwapSizePercent, draft.CpuGovernor = 100, testGovernors()[0]

	var pwMsg string
	pw := func(msg string) (string, error) { pwMsg = msg; return "pw123", nil }
	input := inputLines(
		"", "", "", // Hostname, Username, Timezone
		"1", "", "", // Target disk, Swap, Secure Boot
		"1", "HomeNet", // Interface (wlan0 -> WiFi), WiFi SSID
		"", "", "", // DNS, CPU governor, Voice dictation
		"y", "", "", // Steam, QEMU/KVM, Confirm save
	)
	saved, err, out := runFlow(t, draft, path, input, pw, &det)
	if err != nil || !saved {
		t.Fatalf("saved=%v err=%v out=%s", saved, err, out)
	}
	loaded := loadConfig(t, path)
	if loaded.BlockDevice != "nvme0n1" || loaded.PartNum != 2 || loaded.PartNumPrefix != "p" ||
		loaded.NetDevISO != "wlan0" || loaded.NetDev != "wlp2s0" || !loaded.WiFiEnabled ||
		loaded.WiFiSSID != "HomeNet" || loaded.WiFiPassword != "pw123" ||
		loaded.SwapSizePercent != 100 || !loaded.Steam {
		t.Errorf("saved config = %+v", loaded)
	}
	eq(t, "password prompt message", pwMsg, "> WiFi password [not set (open network)]: ")
	mustContain(t, out, "nvme0n1", "Samsung SSD", "wlan0 (WiFi)", "recommended 100",
		"> Secure Boot [false] (y/n): ", "> Target disk [not selected] (number): ", "Interfaces:")
	mustNotContain(t, out, "pw123", "\x1b[", "(y/n) [false]", "(number) [")
}

func TestRunConfigInvalidInputRetries(t *testing.T) {
	altGovernor := testGovernors()[len(testGovernors())-1]
	path := filepath.Join(t.TempDir(), "parameters.json")
	draft := validDraft()
	input := inputLines(
		"bad host", "newhost", "", "", "", // Hostname retry, Username, Timezone, Target disk
		"150", "40%", "maybe", "y", "", // Swap retry, Secure Boot retry, Interface
		"bad", "1.1.1.1, 8.8.8.8", // DNS retry
		"bogus", altGovernor, // CPU governor retry
		"huge", "small", // Voice dictation retry
		"maybe", "n", "", "", // Steam retry, QEMU/KVM, Confirm save
	)
	saved, err, out := runFlow(t, draft, path, input, nil, nil)
	if err != nil || !saved {
		t.Fatalf("saved=%v err=%v out=%s", saved, err, out)
	}
	loaded := loadConfig(t, path)
	if loaded.Hostname != "newhost" || loaded.SwapSizePercent != 40 || !loaded.SecureBoot ||
		loaded.CpuGovernor != altGovernor || loaded.VoiceToText != "small" || loaded.Steam ||
		!slices.Equal(loaded.DnsServers, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Errorf("saved config = %+v", loaded)
	}
	mustContain(t, out, "invalid hostname", "invalid swap size", "enter y or n",
		"invalid DNS server", "invalid cpu governor", "invalid voice dictation model")

	// Invalid values already loaded from disk cannot be kept with Enter.
	draft2 := validDraft()
	draft2.Hostname = ""
	saved, err, out = runFlow(t, draft2, filepath.Join(t.TempDir(), "parameters.json"),
		"\nfixedhost\n"+strings.Repeat("\n", 12), nil, nil)
	if err != nil || !saved || draft2.Hostname != "fixedhost" {
		t.Fatalf("invalid-current saved=%v err=%v hostname=%q out=%s", saved, err, draft2.Hostname, out)
	}
	mustContain(t, out, "hostname is required")
}

func TestAskTextAndBool(t *testing.T) {
	det := testDetection()
	for _, tc := range []struct{ name, input, start, want, wantErr string }{
		{"retry", "bad host\nnew\n", "old", "new", "invalid hostname"},
		{"invalid current", "\nfixed\n", "", "fixed", "hostname is required"},
		{"keep", "\n", "keep", "keep", ""},
	} {
		p, out := prompterFor(tc.input, det, nil)
		v := tc.start
		if err := p.askText("Hostname", "", &v, config.ValidateHostname); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		eq(t, tc.name+" value", v, tc.want)
		mustContain(t, out.String(), tc.wantErr)
	}
	p, _ := prompterFor("", det, nil)
	v := "keep"
	if err := p.askText("Hostname", "", &v, config.ValidateHostname); !errors.Is(err, io.EOF) {
		t.Errorf("EOF err = %v, want io.EOF", err)
	}

	for _, tc := range []struct {
		name, input string
		start, want bool
	}{
		{"enter keeps false", "\n", false, false}, {"enter keeps true", "\n", true, true},
		{"yes", "y\n", false, true}, {"no", "n\n", true, false}, {"retry", "maybe\nno\n", true, false},
	} {
		p, out := prompterFor(tc.input, det, nil)
		dst := tc.start
		if err := p.askBool("Flag", &dst); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		eq(t, tc.name+" askBool", dst, tc.want)
		mustContain(t, out.String(), "Flag [", "(y/n): ")
		if tc.name == "retry" {
			mustContain(t, out.String(), "enter y or n")
		}
	}
}

func TestPromptUsername(t *testing.T) {
	det := testDetection()
	lookups := 0
	det.lookupUserIDs = func(name string) (int, int, bool) {
		lookups++
		if name == "alice" {
			return 1500, 1501, true
		}
		return 0, 0, false
	}

	cfg := validDraft()
	out := prompt(t, "bad name\nalice\n", det, nil, promptUsername, cfg)
	if cfg.Username != "alice" || cfg.UserID != 1500 || cfg.UserGID != 1501 || lookups != 1 {
		t.Errorf("alice cfg=%q ids=%d:%d lookups=%d", cfg.Username, cfg.UserID, cfg.UserGID, lookups)
	}
	mustContain(t, out, "invalid username")

	lookups = 0
	cfg = validDraft()
	prompt(t, "bob\n", det, nil, promptUsername, cfg)
	if cfg.Username != "bob" || cfg.UserID != 1000 || cfg.UserGID != 1000 || lookups != 1 {
		t.Errorf("bob cfg=%q ids=%d:%d lookups=%d", cfg.Username, cfg.UserID, cfg.UserGID, lookups)
	}

	lookups = 0
	cfg = validDraft()
	prompt(t, "\n", det, nil, promptUsername, cfg)
	if cfg.Username != "user" || cfg.UserID != 1000 || cfg.UserGID != 1000 || lookups != 0 {
		t.Errorf("keep cfg=%q ids=%d:%d lookups=%d", cfg.Username, cfg.UserID, cfg.UserGID, lookups)
	}
}

func TestPromptDisk(t *testing.T) {
	det := testDetection()
	det.listDisks = func() ([]config.DiskInfo, error) {
		return []config.DiskInfo{
			{Name: "nvme0n1", Size: "1T", Model: "Samsung SSD"},
			{Name: "sda", Size: "500G", Model: ""},
		}, nil
	}

	cfg := validDraft()
	out := prompt(t, "9\n1\n", det, nil, promptDisk, cfg)
	if cfg.BlockDevice != "nvme0n1" || cfg.PartNum != 2 || cfg.PartNumPrefix != "p" {
		t.Errorf("disk = %q/%d/%q", cfg.BlockDevice, cfg.PartNum, cfg.PartNumPrefix)
	}
	mustContain(t, out, "0) none (diskless sync config)", "/dev/nvme0n1  1T  Samsung SSD",
		"/dev/sda  500G  unknown model", "choose 0 for none or a disk number 1-2")

	cfg = validDraft()
	prompt(t, "2\n", det, nil, promptDisk, cfg)
	if cfg.BlockDevice != "sda" || cfg.PartNum != 2 || cfg.PartNumPrefix != "" {
		t.Errorf("sda = %q/%d/%q", cfg.BlockDevice, cfg.PartNum, cfg.PartNumPrefix)
	}
	prompt(t, "\n", det, nil, promptDisk, cfg)
	eq(t, "enter keep disk", cfg.BlockDevice, "sda")
	prompt(t, "0\n", det, nil, promptDisk, cfg)
	if cfg.BlockDevice != "" || cfg.PartNum != 0 || cfg.PartNumPrefix != "" {
		t.Errorf("clear = %q/%d/%q", cfg.BlockDevice, cfg.PartNum, cfg.PartNumPrefix)
	}

	cfg = validDraft()
	cfg.BlockDevice, cfg.PartNum, cfg.PartNumPrefix = "sda", 0, ""
	out = prompt(t, "\n0\n", det, nil, promptDisk, cfg)
	eq(t, "invalid current cleared", cfg.BlockDevice, "")
	mustContain(t, out, "invalid partition number")

	fail := testDetection()
	fail.listDisks = func() ([]config.DiskInfo, error) { return nil, errors.New("lsblk exploded") }
	cfg = validDraft()
	cfg.BlockDevice, cfg.PartNum = "sda", 2
	out = prompt(t, "\n", fail, nil, promptDisk, cfg)
	if cfg.BlockDevice != "sda" || cfg.PartNum != 2 {
		t.Errorf("detection failure overwrote disk: %+v", cfg)
	}
	mustContain(t, out, "warning: lsblk exploded")

	empty := testDetection()
	empty.listDisks = func() ([]config.DiskInfo, error) { return nil, nil }
	cfg = validDraft()
	out = prompt(t, "1\n0\n", empty, nil, promptDisk, cfg)
	mustContain(t, out, "No physical disks detected.", "enter 0 for none, or Enter to keep current")
}

func TestPromptInterface(t *testing.T) {
	det := testDetection()
	det.listNetworkInterfaces = func() ([]string, error) { return []string{"eth0", "wlan0"}, nil }
	det.resolvePersistentNetDev = func(dev string) (string, error) {
		switch dev {
		case "eth0":
			return "enp0s3", nil
		case "wlan0":
			return "wlp2s0", nil
		}
		return "", errors.New("unknown interface " + dev)
	}

	cfg := validDraft()
	cfg.NetDevISO, cfg.NetDev, cfg.WiFiEnabled = "", "", false
	out := prompt(t, "2\n", det, nil, promptInterface, cfg)
	if cfg.NetDevISO != "wlan0" || cfg.NetDev != "wlp2s0" || !cfg.WiFiEnabled {
		t.Errorf("wifi = iso:%q net:%q enabled:%v", cfg.NetDevISO, cfg.NetDev, cfg.WiFiEnabled)
	}
	mustContain(t, out, "Interfaces:", "1) eth0 (Ethernet)", "2) wlan0 (WiFi)")

	cfg = validDraft()
	cfg.WiFiEnabled, cfg.WiFiSSID, cfg.WiFiPassword = true, "HomeNet", "secret"
	out = prompt(t, "3\n1\n", det, nil, promptInterface, cfg)
	if cfg.NetDevISO != "eth0" || cfg.NetDev != "enp0s3" || cfg.WiFiEnabled ||
		cfg.WiFiSSID != "HomeNet" || cfg.WiFiPassword != "secret" {
		t.Errorf("ethernet cfg=%+v", cfg)
	}
	mustContain(t, out, "choose an interface number 1-2")

	bad := testDetection()
	bad.listNetworkInterfaces = det.listNetworkInterfaces
	bad.resolvePersistentNetDev = func(dev string) (string, error) {
		if dev == "wlan0" {
			return "", errors.New("net_id returned nothing")
		}
		return dev, nil
	}
	cfg = validDraft()
	out = prompt(t, "2\n\n", bad, nil, promptInterface, cfg)
	if cfg.NetDevISO != "eth0" || cfg.NetDev != "enp0s3" || cfg.WiFiEnabled {
		t.Errorf("resolve failure overwrote interface: %+v", cfg)
	}
	mustContain(t, out, "net_id returned nothing")
	mustNotContain(t, out, "error: error:")

	empty := testDetection()
	empty.listNetworkInterfaces = func() ([]string, error) { return nil, nil }
	cfg = validDraft()
	out = prompt(t, "1\n\n", empty, nil, promptInterface, cfg)
	eq(t, "empty list interface", cfg.NetDev, "enp0s3")
	mustContain(t, out, "No network interfaces detected.",
		"no network interfaces available; press Enter to keep current")

	fail := testDetection()
	fail.listNetworkInterfaces = func() ([]string, error) { return nil, errors.New("sysfs missing") }
	cfg = validDraft()
	out = prompt(t, "\n", fail, nil, promptInterface, cfg)
	eq(t, "detect error interface", cfg.NetDev, "enp0s3")
	mustContain(t, out, "warning: sysfs missing")

	cfg = validDraft()
	cfg.NetDevISO, cfg.NetDev = "", ""
	p, outBuf := prompterFor("\n", empty, nil)
	if err := promptInterface(p, cfg); !errors.Is(err, io.EOF) {
		t.Errorf("empty current err = %v, want io.EOF", err)
	}
	mustContain(t, outBuf.String(), "network device is required")

	for _, tc := range []struct {
		cfg  config.Config
		want string
	}{
		{config.Config{}, "not selected"},
		{config.Config{NetDevISO: "eth0", NetDev: "enp0s3"}, "eth0 -> enp0s3 (Ethernet)"},
		{config.Config{NetDevISO: "wlan0", NetDev: "wlp2s0"}, "wlan0 -> wlp2s0 (WiFi)"},
		{config.Config{NetDev: "enp0s3", WiFiEnabled: true}, "enp0s3 (WiFi)"},
		{config.Config{NetDevISO: "wlan0"}, "wlan0 (WiFi)"},
	} {
		eq(t, "interfaceDisplay", interfaceDisplay(&tc.cfg), tc.want)
	}
}

func TestPromptSwap(t *testing.T) {
	cfg := validDraft()
	out := prompt(t, "150\n40%\n", testDetection(), nil, promptSwap, cfg)
	eq(t, "SwapSizePercent", cfg.SwapSizePercent, 40)
	mustContain(t, out, "recommended 60", "invalid swap size")

	cfg = validDraft()
	prompt(t, "\n", testDetection(), nil, promptSwap, cfg)
	eq(t, "keep SwapSizePercent", cfg.SwapSizePercent, 60)

	cfg = validDraft()
	cfg.SwapSizePercent = 150
	out = prompt(t, "\n25\n", testDetection(), nil, promptSwap, cfg)
	eq(t, "invalid-current SwapSizePercent", cfg.SwapSizePercent, 25)
	mustContain(t, out, "must be between 0 and 100")

	fail := testDetection()
	fail.recommendedSwapPercent = func() (int, error) { return 0, errors.New("no meminfo") }
	cfg = validDraft()
	out = prompt(t, "0\n", fail, nil, promptSwap, cfg)
	eq(t, "zero SwapSizePercent", cfg.SwapSizePercent, 0)
	mustContain(t, out, "0-100, 0 disables")
	mustNotContain(t, out, "recommended")
}

func TestPromptDNS(t *testing.T) {
	cfg := validDraft()
	cfg.DnsServers = []string{}
	out := prompt(t, "d\n", testDetection(), nil, promptDNS, cfg)
	eqSlice(t, "default DnsServers", cfg.DnsServers, config.DNSServersDefault)
	cfg.DnsServers[0] = "changed"
	if config.DNSServersDefault[0] == "changed" {
		t.Error("promptDNS aliased DNSServersDefault")
	}
	mustContain(t, out, "[DHCP (no DNS pinning)]")

	cfg = validDraft()
	out = prompt(t, "h\n", testDetection(), nil, promptDNS, cfg)
	if cfg.DnsServers == nil || len(cfg.DnsServers) != 0 {
		t.Errorf("DHCP DnsServers = %#v, want empty non-nil slice", cfg.DnsServers)
	}
	mustContain(t, out, "[default]")

	cfg = validDraft()
	out = prompt(t, "bad\n1.1.1.1, 8.8.8.8\n", testDetection(), nil, promptDNS, cfg)
	eqSlice(t, "custom DnsServers", cfg.DnsServers, []string{"1.1.1.1", "8.8.8.8"})
	mustContain(t, out, "invalid DNS server")

	cfg = validDraft()
	cfg.DnsServers = []string{"bad"}
	out = prompt(t, "\nh\n", testDetection(), nil, promptDNS, cfg)
	eq(t, "invalid-current DnsServers len", len(cfg.DnsServers), 0)
	mustContain(t, out, "invalid DNS server")
}

func TestPromptWiFi(t *testing.T) {
	cfg := validDraft()
	cfg.WiFiSSID, cfg.WiFiPassword = "HomeNet", "oldpass"
	called := false
	out := prompt(t, "", testDetection(), func(string) (string, error) {
		called = true
		return "unused", nil
	}, promptWiFi, cfg)
	eq(t, "disabled wifi helper called", called, false)
	eq(t, "disabled wifi password", cfg.WiFiPassword, "oldpass")
	if cfg.WiFiSSID != "HomeNet" || out != "" {
		t.Errorf("disabled wifi cfg=%+v out=%q", cfg, out)
	}

	cfg = validDraft()
	cfg.WiFiEnabled, cfg.WiFiSSID, cfg.WiFiPassword = true, "HomeNet", "oldpass"
	var msg string
	out = prompt(t, "\n", testDetection(), func(m string) (string, error) {
		msg = m
		return "", nil
	}, promptWiFi, cfg)
	if msg != "> WiFi password [********]: " || cfg.WiFiPassword != "oldpass" {
		t.Errorf("keep password msg=%q cfg=%+v", msg, cfg)
	}
	mustContain(t, out, "WiFi SSID [HomeNet]")
	mustNotContain(t, out, "oldpass")

	cfg = validDraft()
	cfg.WiFiEnabled = true
	out = prompt(t, "\nHomeNet\n", testDetection(), func(m string) (string, error) {
		msg = m
		return "newpass", nil
	}, promptWiFi, cfg)
	if cfg.WiFiSSID != "HomeNet" || cfg.WiFiPassword != "newpass" ||
		msg != "> WiFi password [not set (open network)]: " {
		t.Errorf("new wifi cfg=%q/%q msg=%q", cfg.WiFiSSID, cfg.WiFiPassword, msg)
	}
	mustContain(t, out, "wifi SSID is required")
	mustNotContain(t, out, "newpass")

	cfg = validDraft()
	cfg.WiFiEnabled, cfg.WiFiSSID, cfg.WiFiPassword = true, "HomeNet", "oldpass"
	p, outBuf := prompterFor("\n", testDetection(), func(string) (string, error) {
		return "", errors.New("operation cancelled")
	})
	err := promptWiFi(p, cfg)
	if err == nil || !strings.Contains(err.Error(), "operation cancelled") {
		t.Errorf("helper error = %v", err)
	}
	eq(t, "helper error password", cfg.WiFiPassword, "oldpass")
	mustNotContain(t, outBuf.String(), "oldpass")
}

func TestPromptGovernor(t *testing.T) {
	det := testDetection()
	det.governorOptions = func() []string { return []string{"powersave", "performance"} }

	cfg := validDraft()
	cfg.CpuGovernor = "bogus"
	out := prompt(t, "\nbogus\nperformance\n", det, nil, promptGovernor, cfg)
	eq(t, "CpuGovernor", cfg.CpuGovernor, "performance")
	mustContain(t, out, "(options: powersave, performance)", "invalid cpu governor")
}

func TestPromptVoice(t *testing.T) {
	for _, tc := range []struct {
		name, current, input, want, wantErr string
	}{
		{"set", "", "small\n", "small", ""},
		{"disable zero", "tiny", "0\n", "", ""},
		{"disable word", "tiny", "disabled\n", "", ""},
		{"retry invalid", "tiny", "huge\nmedium\n", "medium", "invalid voice dictation model"},
		{"invalid current", "huge", "\ntiny\n", "tiny", "invalid voice dictation model"},
		{"enter keeps valid", "small", "\n", "small", ""},
	} {
		cfg := validDraft()
		cfg.VoiceToText = tc.current
		out := prompt(t, tc.input, testDetection(), nil, promptVoice, cfg)
		eq(t, tc.name+" VoiceToText", cfg.VoiceToText, tc.want)
		mustContain(t, out, "tiny/base/small/medium", tc.wantErr)
	}
}
