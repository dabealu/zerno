package config

import (
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func validConfig() *Config {
	return &Config{
		BlockDevice:     "sda",
		PartNum:         2,
		PartNumPrefix:   "",
		Timezone:        "Asia/Singapore",
		Hostname:        "dhost",
		Username:        "user",
		UserID:          1000,
		UserGID:         1000,
		NetDev:          "enp0s3",
		NetDevISO:       "eth0",
		CpuGovernor:     "powersave",
		SwapSizePercent: 60,
	}
}

func TestConfigStringMasksPassword(t *testing.T) {
	cfg := validConfig()
	cfg.WiFiEnabled = true
	cfg.WiFiSSID = "HomeNetwork"
	cfg.WiFiPassword = "super-secret-password"

	s := cfg.String()
	if strings.Contains(s, "super-secret-password") {
		t.Fatal("String() leaked WiFi password")
	}
	if !strings.Contains(s, `"WiFiPassword": "`+MaskedPassword+`"`) {
		t.Errorf("String() missing masked password: %s", s)
	}
	if cfg.WiFiPassword != "super-secret-password" {
		t.Fatal("String() modified the actual password")
	}
}

func TestConfigStringEmptyPasswordRemainsEmpty(t *testing.T) {
	cfg := validConfig()
	cfg.WiFiPassword = ""
	s := cfg.String()
	if !strings.Contains(s, `"WiFiPassword": ""`) {
		t.Errorf("empty password should render as empty, got: %s", s)
	}
	if strings.Contains(s, MaskedPassword) {
		t.Errorf("empty password should not be masked, got: %s", s)
	}
}

func TestClonePreservesSemantics(t *testing.T) {
	cfg := validConfig()
	cfg.DnsServers = []string{"1.1.1.1"}

	clone := cfg.Clone()
	clone.DnsServers[0] = "8.8.8.8"
	clone.SwapSizePercent = 0
	clone.WiFiPassword = "changed"
	if cfg.DnsServers[0] != "1.1.1.1" || cfg.SwapSizePercent != 60 || cfg.WiFiPassword != "" {
		t.Fatal("Clone() aliased mutable fields")
	}

	// nil and explicit empty slices are distinct and must stay that way.
	nilSlice := &Config{}
	if got := nilSlice.Clone(); got.DnsServers != nil {
		t.Errorf("nil DnsServers cloned as %#v", got.DnsServers)
	}
	emptySlice := &Config{DnsServers: []string{}}
	got := emptySlice.Clone()
	if got.DnsServers == nil || len(got.DnsServers) != 0 {
		t.Errorf("empty DnsServers cloned as %#v", got.DnsServers)
	}
}

func TestNewDraftDefaults(t *testing.T) {
	cfg := NewDraft()
	if cfg.Timezone != DefaultTimezone {
		t.Errorf("Timezone = %q, want %q", cfg.Timezone, DefaultTimezone)
	}
	if cfg.Hostname != DefaultHostname {
		t.Errorf("Hostname = %q, want %q", cfg.Hostname, DefaultHostname)
	}
	if cfg.Username != DefaultUsername {
		t.Errorf("Username = %q, want %q", cfg.Username, DefaultUsername)
	}
	if cfg.CpuGovernor != DefaultCPUGovernor {
		t.Errorf("CpuGovernor = %q, want %q", cfg.CpuGovernor, DefaultCPUGovernor)
	}
	if !reflect.DeepEqual(cfg.DnsServers, DNSServersDefault) {
		t.Errorf("DnsServers = %v, want %v", cfg.DnsServers, DNSServersDefault)
	}
	if cfg.DnsServers == nil || &cfg.DnsServers[0] == &DNSServersDefault[0] {
		t.Error("NewDraft must clone DNSServersDefault, not share it")
	}
	if cfg.WiFiEnabled || cfg.SecureBoot || cfg.Steam || cfg.Qemu || cfg.VoiceToText != "" {
		t.Errorf("new draft booleans/voice not defaults: %+v", cfg)
	}
	if cfg.BlockDevice != "" || cfg.PartNum != 0 || cfg.PartNumPrefix != "" {
		t.Errorf("new draft disk should be unselected: %+v", cfg)
	}
	if cfg.NetDev != "" || cfg.NetDevISO != "" {
		t.Errorf("new draft interface should be unselected: %+v", cfg)
	}
	wantSwap := 60
	if pct, err := RecommendedSwapPercent(); err == nil {
		wantSwap = pct
	}
	if cfg.SwapSizePercent != wantSwap {
		t.Errorf("new draft SwapSizePercent = %d, want explicit %d", cfg.SwapSizePercent, wantSwap)
	}
	wantUID, wantGID := DefaultUserID, DefaultUserGID
	if uid, gid, ok := LookupUserIDs(DefaultUsername); ok {
		wantUID, wantGID = uid, gid
	}
	if cfg.UserID != wantUID || cfg.UserGID != wantGID {
		t.Errorf("new draft IDs = %d:%d, want %d:%d", cfg.UserID, cfg.UserGID, wantUID, wantGID)
	}
}

func TestDefaultSwapPercent(t *testing.T) {
	const gib = 1024 * 1024 // KiB per GiB
	cases := []struct {
		name       string
		memTotalKB int64
		want       int
	}{
		{"4 GiB", 4 * gib, 100},
		{"8 GiB", 8 * gib, 100},
		{"16 GiB", 16 * gib, 100},
		{"just above 16 GiB", 16*gib + 1, 60},
		{"32 GiB", 32 * gib, 60},
		{"48 GiB", 48 * gib, 60},
	}
	for _, tc := range cases {
		if got := DefaultSwapPercent(tc.memTotalKB); got != tc.want {
			t.Errorf("%s: DefaultSwapPercent = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestRecommendedSwapPercent(t *testing.T) {
	got, err := RecommendedSwapPercent()
	if err != nil {
		t.Skipf("MemTotal unavailable: %v", err)
	}
	if got != 60 && got != 100 {
		t.Errorf("RecommendedSwapPercent = %d, want 60 or 100", got)
	}
}

func TestConfigDnsServersRoundTrip(t *testing.T) {
	cfg := &Config{DnsServers: []string{"1.1.1.1", "9.9.9.9"}}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.DnsServers, cfg.DnsServers) {
		t.Errorf("DnsServers = %v, want %v", loaded.DnsServers, cfg.DnsServers)
	}

	// "DnsServers": [] (DHCP mode) must round-trip as [] not nil.
	dhcp := &Config{DnsServers: []string{}}
	data, err = json.Marshal(dhcp)
	if err != nil {
		t.Fatal(err)
	}
	var loadedDHCP Config
	if err := json.Unmarshal(data, &loadedDHCP); err != nil {
		t.Fatal(err)
	}
	if loadedDHCP.DnsServers == nil || len(loadedDHCP.DnsServers) != 0 {
		t.Errorf("empty DnsServers must round-trip as [], got %#v", loadedDHCP.DnsServers)
	}

	// Absent legacy key loads as nil -> DHCP/no pinning, not defaults.
	var legacy Config
	if err := json.Unmarshal([]byte(`{"Hostname":"h"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.DnsServers != nil {
		t.Errorf("absent DnsServers = %#v, want nil", legacy.DnsServers)
	}
}

func TestSwapSizePercentRoundTrip(t *testing.T) {
	cfg := &Config{SwapSizePercent: 60}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.SwapSizePercent != 60 {
		t.Errorf("SwapSizePercent = %d, want 60", loaded.SwapSizePercent)
	}

	// An explicit 0 (swap disabled) must survive as 0.
	cfg = &Config{SwapSizePercent: 0}
	data, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.SwapSizePercent != 0 {
		t.Errorf("explicit 0 SwapSizePercent = %d, want 0", loaded.SwapSizePercent)
	}
}

func TestPartNumPrefix(t *testing.T) {
	tests := []struct {
		dev  string
		want string
	}{
		{"sda", ""},
		{"vdb", ""},
		{"hda", ""},
		{"nvme0n1", "p"},
		{"nvme1n1", "p"},
		{"mmcblk0", "p"},
		{"mmcblk1", "p"},
	}
	for _, tt := range tests {
		if got := partNumPrefix(tt.dev); got != tt.want {
			t.Errorf("partNumPrefix(%q) = %q, want %q", tt.dev, got, tt.want)
		}
		if got := PartitionPrefix(tt.dev); got != tt.want {
			t.Errorf("PartitionPrefix(%q) = %q, want %q", tt.dev, got, tt.want)
		}
	}
}

func TestIsWirelessInterface(t *testing.T) {
	for _, dev := range []string{"wlan0", "wlp2s0"} {
		if !IsWirelessInterface(dev) {
			t.Errorf("IsWirelessInterface(%q) = false, want true", dev)
		}
	}
	for _, dev := range []string{"", "eth0", "enp0s3", "lo"} {
		if IsWirelessInterface(dev) {
			t.Errorf("IsWirelessInterface(%q) = true, want false", dev)
		}
	}
}

func TestParseDNSServers(t *testing.T) {
	got, err := ParseDNSServers("1.1.1.1, 8.8.8.8 2606:4700:4700::1111")
	if err != nil {
		t.Fatalf("ParseDNSServers error = %v", err)
	}
	want := []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseDNSServers = %v, want %v", got, want)
	}
	for _, input := range []string{"", " ", "not-an-ip", "1.1.1.1, bad", "fe80::1%eth0"} {
		if _, err := ParseDNSServers(input); err == nil {
			t.Errorf("ParseDNSServers(%q) should fail", input)
		}
	}
}

func TestValidateValidAndDiskless(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := validConfig().ValidateStrict(); err != nil {
		t.Fatalf("ValidateStrict alias rejected valid config: %v", err)
	}

	diskless := validConfig()
	diskless.BlockDevice = ""
	diskless.PartNum = 0
	diskless.PartNumPrefix = ""
	if err := diskless.Validate(); err != nil {
		t.Fatalf("diskless config rejected for sync: %v", err)
	}
}

func TestValidateCommonFields(t *testing.T) {
	oldGovernorOptions := governorOptions
	governorOptions = func() []string { return []string{"powersave", "performance"} }
	t.Cleanup(func() { governorOptions = oldGovernorOptions })

	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"hostname required", func(c *Config) { c.Hostname = "" }, "hostname is required"},
		{"hostname syntax", func(c *Config) { c.Hostname = "my host" }, "invalid hostname"},
		{"username required", func(c *Config) { c.Username = "" }, "username is required"},
		{"username syntax", func(c *Config) { c.Username = "user;x" }, "invalid username"},
		{"timezone required", func(c *Config) { c.Timezone = "" }, "timezone is required"},
		{"timezone syntax", func(c *Config) { c.Timezone = "Mars Olympus" }, "invalid timezone"},
		{"block device syntax", func(c *Config) { c.BlockDevice = "sda;rm" }, "invalid block device"},
		{"partnum zero", func(c *Config) { c.PartNum = 0 }, "invalid partition number"},
		{"partnum negative", func(c *Config) { c.PartNum = -1 }, "invalid partition number"},
		{"nvme prefix missing", func(c *Config) {
			c.BlockDevice = "nvme0n1"
			c.PartNumPrefix = ""
		}, "invalid partition prefix"},
		{"sda prefix wrong", func(c *Config) { c.PartNumPrefix = "p" }, "invalid partition prefix"},
		{"netdev required", func(c *Config) { c.NetDev = "" }, "network device is required"},
		{"wifi enabled missing ssid", func(c *Config) {
			c.WiFiEnabled = true
			c.WiFiSSID = ""
		}, "wifi SSID is required"},
		{"governor required", func(c *Config) { c.CpuGovernor = "" }, "cpu governor is required"},
		{"governor syntax", func(c *Config) { c.CpuGovernor = "userspace;rm" }, "invalid cpu governor"},
		{"governor not offered", func(c *Config) { c.CpuGovernor = "schedutil" }, "invalid cpu governor"},
		{"voice model", func(c *Config) { c.VoiceToText = "large" }, "invalid voice dictation model"},
		{"swap negative", func(c *Config) { c.SwapSizePercent = -1 }, "invalid swap size"},
		{"swap too large", func(c *Config) { c.SwapSizePercent = 101 }, "invalid swap size"},
		{"dns invalid", func(c *Config) { c.DnsServers = []string{"1.1.1.1", "nope"} }, "invalid DNS server"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("expected error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || len(ve.Problems) == 0 {
				t.Errorf("error type = %T, want *ValidationError with problems", err)
			}
		})
	}
}

func TestValidateLegacyOptionalFields(t *testing.T) {
	oldGovernorOptions := governorOptions
	governorOptions = func() []string { return []string{"powersave", "performance"} }
	t.Cleanup(func() { governorOptions = oldGovernorOptions })

	// Legacy JSON without SecureBoot, SwapSizePercent, DnsServers, VoiceToText,
	// Steam, Qemu, NetDevISO, WiFi fields.
	raw := `{
		"BlockDevice":"sda",
		"PartNum":2,
		"PartNumPrefix":"",
		"Timezone":"UTC",
		"Hostname":"legacyhost",
		"Username":"legacyuser",
		"UserID":1000,
		"UserGID":1000,
		"NetDev":"enp0s3",
		"CpuGovernor":"powersave"
	}`
	var cfg Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("legacy config rejected: %v", err)
	}
	if cfg.SecureBoot || cfg.Steam || cfg.Qemu || cfg.WiFiEnabled {
		t.Errorf("legacy bool defaults not false: %+v", cfg)
	}
	if cfg.DnsServers != nil || cfg.SwapSizePercent != 0 {
		t.Errorf("legacy optional keys should be zero: DNS=%#v swap=%d", cfg.DnsServers, cfg.SwapSizePercent)
	}
	if cfg.VoiceToText != "" || cfg.NetDevISO != "" {
		t.Errorf("legacy optional strings should be empty: %+v", cfg)
	}
}

func TestParametersPathResolution(t *testing.T) {
	oldOverride := paramsFileOverride
	paramsFileOverride = ""
	t.Cleanup(func() { paramsFileOverride = oldOverride })

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	if got := getParametersFile(); got != filepath.Join(home, ".zerno", "parameters.json") {
		t.Errorf("getParametersFile() = %q, want under HOME", got)
	}
	if got := getConfigDir(); got != filepath.Join(home, ".zerno") {
		t.Errorf("getConfigDir() = %q, want %q", got, filepath.Join(home, ".zerno"))
	}

	override := filepath.Join(t.TempDir(), "custom.json")
	paramsFileOverride = override
	if got := getParametersFile(); got != override {
		t.Errorf("getParametersFile() override = %q, want %q", got, override)
	}
	if got := ParametersPath(); got != override {
		t.Errorf("ParametersPath() = %q, want %q", got, override)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadForEditMissingAndMalformed(t *testing.T) {
	oldOverride := paramsFileOverride
	t.Cleanup(func() { paramsFileOverride = oldOverride })

	missing := filepath.Join(t.TempDir(), "missing", "parameters.json")
	paramsFileOverride = missing
	cfg, path, exists, err := LoadForEdit()
	if err != nil || exists || cfg != nil || path != missing {
		t.Fatalf("missing LoadForEdit = cfg:%v path:%q exists:%v err:%v", cfg, path, exists, err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("LoadForEdit created missing file: %v", err)
	}
	if _, err := Load(); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missing) {
		t.Errorf("Load() missing error = %v, want os.ErrNotExist + path", err)
	}

	malformedPath := filepath.Join(t.TempDir(), "parameters.json")
	malformedContent := `{"Hostname": "broken"` // truncated JSON
	writeTestFile(t, malformedPath, malformedContent)
	paramsFileOverride = malformedPath

	cfg, path, exists, err = LoadForEdit()
	if cfg != nil || path != malformedPath || !exists {
		t.Errorf("malformed LoadForEdit returned cfg:%v path:%q exists:%v", cfg, path, exists)
	}
	if !errors.Is(err, ErrInvalidJSON) || !strings.Contains(err.Error(), malformedPath) {
		t.Errorf("malformed LoadForEdit error = %v, want ErrInvalidJSON + path", err)
	}
	gotContent, readErr := os.ReadFile(malformedPath)
	if readErr != nil || string(gotContent) != malformedContent {
		t.Errorf("malformed file modified: content=%q err=%v", gotContent, readErr)
	}
	if _, err := Load(); !errors.Is(err, ErrInvalidJSON) || !strings.Contains(err.Error(), malformedPath) {
		t.Errorf("Load() malformed error = %v, want ErrInvalidJSON + path", err)
	}

	wrongTypePath := filepath.Join(t.TempDir(), "parameters.json")
	writeTestFile(t, wrongTypePath, `{"Hostname": 5}`)
	paramsFileOverride = wrongTypePath
	if _, _, _, err := LoadForEdit(); !errors.Is(err, ErrInvalidJSON) {
		t.Errorf("wrong-type JSON error = %v, want ErrInvalidJSON", err)
	}

	dirPath := t.TempDir()
	paramsFileOverride = dirPath
	if _, _, _, err := LoadForEdit(); err == nil || errors.Is(err, ErrInvalidJSON) {
		t.Errorf("read error from directory = %v, want non-JSON read error", err)
	} else if !strings.Contains(err.Error(), dirPath) {
		t.Errorf("read error missing path: %v", err)
	}
}

func TestLoadForEditAllowsInvalidFieldsForCorrection(t *testing.T) {
	oldOverride := paramsFileOverride
	t.Cleanup(func() { paramsFileOverride = oldOverride })

	path := filepath.Join(t.TempDir(), "parameters.json")
	raw := `{"Hostname":"","Username":"user","Timezone":"UTC","NetDev":"","WiFiEnabled":true}`
	writeTestFile(t, path, raw)
	paramsFileOverride = path

	cfg, gotPath, exists, err := LoadForEdit()
	if err != nil || !exists || gotPath != path {
		t.Fatalf("LoadForEdit error=%v exists=%v path=%q", err, exists, gotPath)
	}
	if cfg.Hostname != "" || !cfg.WiFiEnabled {
		t.Errorf("LoadForEdit changed fields: %+v", cfg)
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("draft with invalid fields should fail common validation")
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load() should validate common fields")
	} else if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "hostname is required") {
		t.Errorf("Load() error = %v, want path and reason", err)
	}
}

func TestLoadLegacyValid(t *testing.T) {
	oldOverride := paramsFileOverride
	paramsFileOverride = ""
	t.Cleanup(func() { paramsFileOverride = oldOverride })

	path := filepath.Join(t.TempDir(), "parameters.json")
	raw := `{"BlockDevice":"sda","PartNum":2,"PartNumPrefix":"","Timezone":"UTC","Hostname":"h","Username":"u","UserID":1000,"UserGID":1000,"NetDev":"enp0s3","CpuGovernor":"powersave"}`
	writeTestFile(t, path, raw)
	paramsFileOverride = path

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() legacy error = %v", err)
	}
	if cfg.SecureBoot {
		t.Error("legacy SecureBoot should default to false")
	}
	if cfg.DnsServers != nil || cfg.SwapSizePercent != 0 {
		t.Errorf("legacy optional fields not zero: DNS=%#v swap=%d", cfg.DnsServers, cfg.SwapSizePercent)
	}
}

func TestSaveToAtomicAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", ".zerno")
	path := filepath.Join(dir, "parameters.json")
	cfg := validConfig()
	cfg.WiFiEnabled = true
	cfg.WiFiSSID = "Home Network"
	cfg.WiFiPassword = "hunter2"

	if err := cfg.SaveTo(path); err != nil {
		t.Fatalf("SaveTo error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0640 {
		t.Errorf("mode = %o, want 0640", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "parameters.json" {
		t.Errorf("unexpected leftover files in %s: %v", dir, entries)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.WiFiPassword != "hunter2" {
		t.Errorf("saved password = %q, want intact actual value", loaded.WiFiPassword)
	}
	if loaded.Hostname != cfg.Hostname || loaded.BlockDevice != cfg.BlockDevice || loaded.PartNum != 2 {
		t.Errorf("saved config mismatch: %+v", loaded)
	}

	// Replacing an existing file enforces 0640 again and removes old content.
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	updated := validConfig()
	updated.Hostname = "updated-host"
	if err := updated.SaveTo(path); err != nil {
		t.Fatalf("SaveTo replace error = %v", err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0640 {
		t.Errorf("replaced mode = %o, want 0640", got)
	}
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "updated-host") || strings.Contains(string(data), "Home Network") {
		t.Errorf("replacement content = %s", data)
	}
}

func TestSaveToValidationFailurePreservesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "parameters.json")
	oldContent := `{"old": true}`
	writeTestFile(t, path, oldContent)

	invalid := validConfig()
	invalid.Hostname = ""
	if err := invalid.SaveTo(path); err == nil {
		t.Fatal("SaveTo accepted invalid config")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != oldContent {
		t.Errorf("existing file changed on validation failure: %q err=%v", got, err)
	}

	newPath := filepath.Join(dir, "new", "parameters.json")
	if err := invalid.SaveTo(newPath); err == nil {
		t.Fatal("SaveTo accepted invalid config at new path")
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Errorf("SaveTo created file/dir on validation failure: %v", err)
	}
}

func TestSaveResolvesParametersPath(t *testing.T) {
	oldOverride := paramsFileOverride
	t.Cleanup(func() { paramsFileOverride = oldOverride })
	path := filepath.Join(t.TempDir(), "parameters.json")
	paramsFileOverride = path

	cfg := validConfig()
	cfg.WiFiPassword = "secret"
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Errorf("mode = %o, want 0640", info.Mode().Perm())
	}
	if _, err := Load(); err != nil {
		t.Errorf("Load after Save error = %v", err)
	}
}

func TestSaveToWriteError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	writeTestFile(t, blocker, "not a directory")
	// Parent path component is a regular file, so MkdirAll or temp creation fails.
	if err := validConfig().SaveTo(filepath.Join(blocker, "parameters.json")); err == nil {
		t.Fatal("SaveTo under a regular file should fail")
	}
}

func TestValidateBootstrap(t *testing.T) {
	oldEuid, oldDisks, oldUEFI := geteuid, detectDisks, checkUEFI
	t.Cleanup(func() {
		geteuid, detectDisks, checkUEFI = oldEuid, oldDisks, oldUEFI
	})
	geteuid = func() int { return 0 }
	checkUEFI = func() error { return nil }
	detectDisks = func() ([]DiskInfo, error) {
		return []DiskInfo{{Name: "sda", Size: "100G", Model: "Disk"}}, nil
	}

	if err := validConfig().ValidateBootstrap(); err != nil {
		t.Fatalf("valid bootstrap config rejected: %v", err)
	}

	nonRoot := validConfig()
	geteuid = func() int { return 1000 }
	if err := nonRoot.ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "requires root") {
		t.Errorf("non-root bootstrap error = %v", err)
	}
	geteuid = func() int { return 0 }

	checkUEFI = func() error { return errors.New("UEFI missing") }
	if err := validConfig().ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "UEFI missing") {
		t.Errorf("UEFI bootstrap error = %v", err)
	}
	checkUEFI = func() error { return nil }

	diskless := validConfig()
	diskless.BlockDevice = ""
	diskless.PartNum = 0
	diskless.PartNumPrefix = ""
	if err := diskless.ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "target disk is required") {
		t.Errorf("diskless bootstrap error = %v", err)
	}

	wrongPart := validConfig()
	wrongPart.PartNum = 1
	if err := wrongPart.ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "partition number must be 2") {
		t.Errorf("wrong partition bootstrap error = %v", err)
	}

	missingDisk := validConfig()
	missingDisk.BlockDevice = "sdb"
	missingDisk.PartNumPrefix = ""
	if err := missingDisk.ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing disk bootstrap error = %v", err)
	}

	detectDisks = func() ([]DiskInfo, error) { return nil, errors.New("lsblk failed") }
	if err := validConfig().ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "lsblk failed") {
		t.Errorf("disk detection bootstrap error = %v", err)
	}
	detectDisks = func() ([]DiskInfo, error) {
		return []DiskInfo{{Name: "sda"}}, nil
	}

	nvme := validConfig()
	nvme.BlockDevice = "nvme0n1"
	nvme.PartNumPrefix = ""
	if err := nvme.ValidateBootstrap(); err == nil || !strings.Contains(err.Error(), "invalid partition prefix") {
		t.Errorf("prefix mismatch error = %v", err)
	}
}

func TestValidateSync(t *testing.T) {
	oldEuid, oldLookup := geteuid, lookupAccountIDs
	t.Cleanup(func() { geteuid, lookupAccountIDs = oldEuid, oldLookup })
	geteuid = func() int { return 0 }
	lookupAccountIDs = func(username string) (int, int, bool) {
		if username == "user" {
			return 1000, 1000, true
		}
		return 0, 0, false
	}

	diskless := validConfig()
	diskless.BlockDevice = ""
	diskless.PartNum = 0
	diskless.PartNumPrefix = ""
	if err := diskless.ValidateSync(); err != nil {
		t.Fatalf("diskless sync rejected: %v", err)
	}

	geteuid = func() int { return 1000 }
	if err := diskless.ValidateSync(); err == nil || !strings.Contains(err.Error(), "requires root") {
		t.Errorf("non-root sync error = %v", err)
	}
	geteuid = func() int { return 0 }

	missingUser := validConfig()
	missingUser.Username = "ghost"
	if err := missingUser.ValidateSync(); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing user sync error = %v", err)
	}

	uidMismatch := validConfig()
	uidMismatch.UserID = 1001
	if err := uidMismatch.ValidateSync(); err == nil || !strings.Contains(err.Error(), "UID:GID 1000:1000") {
		t.Errorf("UID mismatch sync error = %v", err)
	}

	gidMismatch := validConfig()
	gidMismatch.UserGID = 1001
	if err := gidMismatch.ValidateSync(); err == nil || !strings.Contains(err.Error(), "UID:GID 1000:1000") {
		t.Errorf("GID mismatch sync error = %v", err)
	}

	invalidCommon := validConfig()
	invalidCommon.Hostname = ""
	if err := invalidCommon.ValidateSync(); err == nil || !strings.Contains(err.Error(), "hostname is required") {
		t.Errorf("common validation error not propagated to sync: %v", err)
	}
}

func TestIsArchISOAndCheckUEFI(t *testing.T) {
	oldISO, oldUEFI := archISOPath, uefiPath
	t.Cleanup(func() { archISOPath, uefiPath = oldISO, oldUEFI })

	dir := t.TempDir()
	archISOPath = dir
	if !IsArchISO() {
		t.Error("IsArchISO() = false for existing path")
	}
	archISOPath = filepath.Join(dir, "missing")
	if IsArchISO() {
		t.Error("IsArchISO() = true for missing path")
	}

	uefiPath = dir
	if err := CheckUEFI(); err != nil {
		t.Errorf("CheckUEFI() = %v for existing path", err)
	}
	uefiPath = filepath.Join(dir, "missing")
	if err := CheckUEFI(); err == nil || !strings.Contains(err.Error(), "UEFI") {
		t.Errorf("CheckUEFI() missing = %v, want UEFI error", err)
	}
}

func TestLookupUserIDs(t *testing.T) {
	if _, _, ok := LookupUserIDs(""); ok {
		t.Error("LookupUserIDs empty username should fail")
	}
	if _, _, ok := LookupUserIDs("definitely-no-such-user-zerno"); ok {
		t.Error("LookupUserIDs nonexistent user should fail")
	}
	u, err := user.Current()
	if err != nil {
		t.Skipf("user.Current unavailable: %v", err)
	}
	uid, gid, ok := LookupUserIDs(u.Username)
	if !ok || uid < 0 || gid < 0 {
		t.Errorf("LookupUserIDs(%q) = %d:%d ok=%v", u.Username, uid, gid, ok)
	}
}

func TestListDisksParsesLsblkJSON(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
cat <<'EOF'
{"blockdevices":[
 {"name":"loop0","size":"1G","model":null,"type":"loop"},
 {"name":"nvme0n1","size":"931.5G","model":"Samsung SSD","type":"disk"},
 {"name":"sda","size":"500G","model":"","type":"disk"}
]}
EOF
`
	if err := os.WriteFile(filepath.Join(bin, "lsblk"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	disks, err := ListDisks()
	if err != nil {
		t.Fatalf("ListDisks error = %v", err)
	}
	want := []DiskInfo{
		{Name: "nvme0n1", Size: "931.5G", Model: "Samsung SSD"},
		{Name: "sda", Size: "500G", Model: ""},
	}
	if !reflect.DeepEqual(disks, want) {
		t.Errorf("ListDisks = %#v, want %#v", disks, want)
	}
}

func TestResolvePersistentNetDev(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
echo "ID_NET_NAME_PATH=wlp2s0"
`
	if err := os.WriteFile(filepath.Join(bin, "udevadm"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := ResolvePersistentNetDev("wlan0")
	if err != nil || got != "wlp2s0" {
		t.Errorf("ResolvePersistentNetDev = %q, %v; want wlp2s0", got, err)
	}

	emptyScript := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "udevadm"), []byte(emptyScript), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePersistentNetDev("wlan0"); err == nil || !strings.Contains(err.Error(), "failed to resolve persistent interface name") {
		t.Errorf("empty udevadm output error = %v", err)
	}
}
