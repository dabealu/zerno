package ui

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
)

func eq[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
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
		DnsServers: slices.Clone(config.DNSServersRecommended),
	}
}

func inputLines(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func prompterFor(input string, det detection, pw PasswordPrompt) (*prompter, *bytes.Buffer) {
	var out bytes.Buffer
	if pw == nil {
		pw = func(string) (string, error) { return "", nil }
	}
	p := newPrompter(strings.NewReader(input), &out, pw, det)
	p.color = false
	return p, &out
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
	mustContain(t, out, "Configuration to save", `"WiFiPassword": "`+config.MaskedPassword+`"`, "Save this configuration?")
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
		mustContain(t, out, "Save this configuration?", config.MaskedPassword)
		mustNotContain(t, out, "topsecret")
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
		eq(t, "password modified", draft.WiFiPassword, "keepsecret")
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("password failure created config: %v", statErr)
		}
		mustNotContain(t, out, "Configuration to save", "keepsecret")
	})

	t.Run("save and read errors return errors", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		saved, err, _ := runFlow(t, validDraft(), filepath.Join(blocker, "parameters.json"), strings.Repeat("\n", 13), nil, nil)
		if err == nil || saved || !strings.Contains(err.Error(), "save configuration") {
			t.Fatalf("save failure: saved=%v err=%v", saved, err)
		}

		path := filepath.Join(t.TempDir(), "parameters.json")
		var out bytes.Buffer
		det := testDetection()
		saved, err = RunConfig(validDraft(), Options{In: errReader{}, Out: &out, Path: path, detect: &det})
		if err == nil || saved || !strings.Contains(err.Error(), "input failure") {
			t.Fatalf("read failure: saved=%v err=%v", saved, err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("read error created config: %v", statErr)
		}
	})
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
	mustContain(t, out, "nvme0n1", "Samsung SSD", "wlan0 (WiFi)", "recommended 100")
	mustNotContain(t, out, "pw123", "\x1b[")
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
	mustContain(t, out, "invalid hostname", "invalid swap size", "invalid DNS server", "invalid cpu governor")
}

func TestPromptConfirmAndBool(t *testing.T) {
	det := testDetection()
	for _, tc := range []struct {
		name, input string
		want        bool
	}{
		{"enter", "\n", true}, {"yes", "yes\n", true}, {"no", "n\n", false},
		{"retry", "wat\n\n", true}, {"invalid cancel", "wat\nn\n", false}, {"eof", "", false},
	} {
		p, out := prompterFor(tc.input, det, nil)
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
	flag := true
	p, _ := prompterFor("\n", det, nil)
	if err := p.askBool("Flag", &flag); err != nil || !flag {
		t.Errorf("askBool keep = %v, %v", flag, err)
	}
}

func TestPromptUsername(t *testing.T) {
	det := testDetection()
	det.lookupUserIDs = func(name string) (int, int, bool) {
		switch name {
		case "alice":
			return 1500, 1501, true
		case "user":
			return 1001, 1002, true
		}
		return 0, 0, false
	}
	cfg := validDraft()
	mustContain(t, prompt(t, "bad name\nalice\n", det, nil, promptUsername, cfg), "invalid username")
	if cfg.Username != "alice" || cfg.UserID != 1500 || cfg.UserGID != 1501 {
		t.Errorf("alice cfg=%q ids=%d:%d", cfg.Username, cfg.UserID, cfg.UserGID)
	}

	// Pressing Enter refreshes IDs for an existing account with stale config.
	cfg = validDraft()
	prompt(t, "\n", det, nil, promptUsername, cfg)
	if cfg.Username != "user" || cfg.UserID != 1001 || cfg.UserGID != 1002 {
		t.Errorf("refresh cfg=%q ids=%d:%d", cfg.Username, cfg.UserID, cfg.UserGID)
	}

	// Unknown accounts keep configured IDs for bootstrap to create.
	cfg = validDraft()
	cfg.Username, cfg.UserID, cfg.UserGID = "ghost", 1234, 5678
	prompt(t, "\n", det, nil, promptUsername, cfg)
	if cfg.Username != "ghost" || cfg.UserID != 1234 || cfg.UserGID != 5678 {
		t.Errorf("unknown cfg=%q ids=%d:%d", cfg.Username, cfg.UserID, cfg.UserGID)
	}
}

func TestPromptScanFallbacks(t *testing.T) {
	diskDet := testDetection()
	diskDet.listDisks = func() ([]config.DiskInfo, error) { return nil, errors.New("lsblk exploded") }
	cfg := validDraft()
	cfg.BlockDevice, cfg.PartNum = "sda", 2
	mustContain(t, prompt(t, "\n", diskDet, nil, promptDisk, cfg), "warning: lsblk exploded")
	if cfg.BlockDevice != "sda" || cfg.PartNum != 2 {
		t.Errorf("detection failure overwrote disk: %+v", cfg)
	}

	diskDet.listDisks = func() ([]config.DiskInfo, error) { return nil, nil }
	cfg = validDraft()
	mustContain(t, prompt(t, "1\n\n", diskDet, nil, promptDisk, cfg),
		"No physical disks detected.", "enter 0 for none, or Enter to keep current")

	intDet := testDetection()
	intDet.listNetworkInterfaces = func() ([]string, error) { return []string{"eth0", "wlan0"}, nil }
	intDet.resolvePersistentNetDev = func(string) (string, error) {
		return "", errors.New("net_id returned nothing")
	}
	cfg = validDraft()
	mustContain(t, prompt(t, "2\n\n", intDet, nil, promptInterface, cfg), "net_id returned nothing")
	if cfg.NetDevISO != "eth0" || cfg.NetDev != "enp0s3" || cfg.WiFiEnabled {
		t.Errorf("resolve failure overwrote interface: %+v", cfg)
	}

	intDet.resolvePersistentNetDev = func(string) (string, error) { return "enp0s3", nil }
	cfg = validDraft()
	cfg.WiFiEnabled = true
	prompt(t, "1\n", intDet, nil, promptInterface, cfg)
	if cfg.NetDevISO != "eth0" || cfg.NetDev != "enp0s3" || cfg.WiFiEnabled {
		t.Errorf("ethernet selection should clear WiFi: %+v", cfg)
	}

	intDet.listNetworkInterfaces = func() ([]string, error) { return nil, errors.New("sysfs missing") }
	cfg = validDraft()
	mustContain(t, prompt(t, "\n", intDet, nil, promptInterface, cfg), "warning: sysfs missing")
	eq(t, "detect error keeps interface", cfg.NetDev, "enp0s3")
}

func TestSmallPromptChoices(t *testing.T) {
	cfg := validDraft()
	cfg.DnsServers = []string{}
	out := prompt(t, "r\n", testDetection(), nil, promptDNS, cfg)
	if !slices.Equal(cfg.DnsServers, config.DNSServersRecommended) {
		t.Errorf("recommended DNS = %v", cfg.DnsServers)
	}
	cfg.DnsServers[0] = "changed"
	if config.DNSServersRecommended[0] == "changed" {
		t.Error("promptDNS aliased DNSServersRecommended")
	}
	mustContain(t, out, "[current]", "r=recommended", "c=current", "d=DHCP")

	// Enter keeps the current list, including a custom one.
	cfg = validDraft()
	cfg.DnsServers = []string{"9.9.9.9"}
	prompt(t, "\n", testDetection(), nil, promptDNS, cfg)
	if !slices.Equal(cfg.DnsServers, []string{"9.9.9.9"}) {
		t.Errorf("enter DNS = %v", cfg.DnsServers)
	}

	// current explicitly keeps the configured list.
	cfg = validDraft()
	cfg.DnsServers = []string{"9.9.9.9"}
	prompt(t, "c\n", testDetection(), nil, promptDNS, cfg)
	if !slices.Equal(cfg.DnsServers, []string{"9.9.9.9"}) {
		t.Errorf("current DNS = %v", cfg.DnsServers)
	}

	// An absent/null list stays DHCP but is materialized as [] for the file.
	cfg = validDraft()
	cfg.DnsServers = nil
	prompt(t, "\n", testDetection(), nil, promptDNS, cfg)
	if cfg.DnsServers == nil || len(cfg.DnsServers) != 0 {
		t.Errorf("nil DNS not normalized to empty slice: %#v", cfg.DnsServers)
	}

	cfg = validDraft()
	prompt(t, "d\n", testDetection(), nil, promptDNS, cfg)
	if cfg.DnsServers == nil || len(cfg.DnsServers) != 0 {
		t.Errorf("DHCP DnsServers = %#v, want empty non-nil slice", cfg.DnsServers)
	}

	for _, input := range []string{"0\n", "disabled\n"} {
		cfg := validDraft()
		cfg.VoiceToText = "tiny"
		prompt(t, input, testDetection(), nil, promptVoice, cfg)
		eq(t, "voice disabled", cfg.VoiceToText, "")
	}

	cfg = validDraft()
	cfg.WiFiEnabled, cfg.WiFiSSID, cfg.WiFiPassword = true, "HomeNet", "oldpass"
	out = prompt(t, "\n", testDetection(), nil, promptWiFi, cfg)
	eq(t, "kept WiFi password", cfg.WiFiPassword, "oldpass")
	mustNotContain(t, out, "oldpass")
}
