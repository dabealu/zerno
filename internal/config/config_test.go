package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

func validConfig() *Config {
	governor := "powersave"
	if opts := GovernorOptions(); len(opts) > 0 {
		governor = opts[0]
	}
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
		CpuGovernor:     governor,
		SwapSizePercent: 60,
	}
}

func setupConfigHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	return home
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

func TestConfigStringMasksPassword(t *testing.T) {
	cfg := validConfig()
	cfg.WiFiPassword = "super-secret-password"
	s := cfg.String()
	if strings.Contains(s, cfg.WiFiPassword) {
		t.Fatal("String() leaked WiFi password")
	}
	if !strings.Contains(s, `"WiFiPassword": "`+MaskedPassword+`"`) {
		t.Errorf("String() missing masked password: %s", s)
	}
	if cfg.WiFiPassword != "super-secret-password" {
		t.Fatal("String() modified the actual password")
	}

	cfg.WiFiPassword = ""
	s = cfg.String()
	if !strings.Contains(s, `"WiFiPassword": ""`) || strings.Contains(s, MaskedPassword) {
		t.Errorf("empty password should render as empty, got: %s", s)
	}
}

func TestNewDraftDefaults(t *testing.T) {
	cfg := NewDraft()
	wantSwap := 60
	if pct, err := RecommendedSwapPercent(); err == nil {
		wantSwap = pct
	}
	wantUID, wantGID := 1000, 1000
	if uid, gid, ok := LookupUserIDs(DefaultUsername); ok {
		wantUID, wantGID = uid, gid
	}
	if cfg.Timezone != DefaultTimezone || cfg.Hostname != DefaultHostname ||
		cfg.Username != DefaultUsername || cfg.CpuGovernor != DefaultCPUGovernor ||
		cfg.UserID != wantUID || cfg.UserGID != wantGID ||
		cfg.SwapSizePercent != wantSwap {
		t.Errorf("new draft defaults = %+v", cfg)
	}
	if cfg.WiFiEnabled || cfg.SecureBoot || cfg.Steam || cfg.Qemu || cfg.VoiceToText != "" {
		t.Errorf("new draft optional flags not defaults: %+v", cfg)
	}
	if cfg.BlockDevice != "" || cfg.PartNum != 0 || cfg.PartNumPrefix != "" ||
		cfg.NetDev != "" || cfg.NetDevISO != "" {
		t.Errorf("new draft disk/interface should be unselected: %+v", cfg)
	}
	eqSlice(t, "NewDraft DnsServers", cfg.DnsServers, DNSServersDefault)
	cfg.DnsServers[0] = "changed"
	if DNSServersDefault[0] == "changed" {
		t.Error("NewDraft shared DNSServersDefault")
	}
}

func TestDefaultSwapPercent(t *testing.T) {
	const gib = 1024 * 1024 // KiB per GiB
	for _, tc := range []struct {
		memKB int64
		want  int
	}{
		{4 * gib, 100},
		{8 * gib, 100},
		{16 * gib, 100},
		{16*gib + 1, 60},
		{32 * gib, 60},
	} {
		eq(t, "DefaultSwapPercent", DefaultSwapPercent(tc.memKB), tc.want)
	}
}

func TestConfigJSONOptionalFields(t *testing.T) {
	roundTrip := func(c *Config) Config {
		t.Helper()
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var got Config
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	cfg := &Config{DnsServers: []string{"1.1.1.1", "9.9.9.9"}, SwapSizePercent: 60}
	got := roundTrip(cfg)
	eqSlice(t, "round-trip DnsServers", got.DnsServers, cfg.DnsServers)
	eq(t, "round-trip SwapSizePercent", got.SwapSizePercent, 60)

	// Explicit DHCP [] and swap 0 must survive as empty/non-nil and 0.
	got = roundTrip(&Config{DnsServers: []string{}, SwapSizePercent: 0})
	if got.DnsServers == nil || len(got.DnsServers) != 0 || got.SwapSizePercent != 0 {
		t.Errorf("explicit empty round-trip = DNS:%#v swap:%d", got.DnsServers, got.SwapSizePercent)
	}

	// Absent legacy keys reload as nil -> no DNS pinning, not defaults.
	var legacy Config
	if err := json.Unmarshal([]byte(`{"Hostname":"h"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.DnsServers != nil || legacy.SwapSizePercent != 0 {
		t.Errorf("absent keys = DNS:%#v swap:%d", legacy.DnsServers, legacy.SwapSizePercent)
	}
}

func TestPartitionPrefixAndWireless(t *testing.T) {
	for _, tc := range []struct {
		dev, prefix string
		wireless    bool
	}{
		{"sda", "", false},
		{"vdb", "", false},
		{"nvme0n1", "p", false},
		{"mmcblk0", "p", false},
		{"wlan0", "", true},
		{"wlp2s0", "", true},
		{"eth0", "", false},
		{"", "", false},
	} {
		eq(t, "PartitionPrefix("+tc.dev+")", PartitionPrefix(tc.dev), tc.prefix)
		eq(t, "IsWirelessInterface("+tc.dev+")", IsWirelessInterface(tc.dev), tc.wireless)
	}
}

func TestParseDNSServers(t *testing.T) {
	got, err := ParseDNSServers("1.1.1.1, 8.8.8.8;2606:4700:4700::1111")
	if err != nil {
		t.Fatalf("ParseDNSServers error = %v", err)
	}
	eqSlice(t, "ParseDNSServers", got, []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"})
	for _, input := range []string{"", " ", "not-an-ip", "1.1.1.1, bad", "fe80::1%eth0"} {
		if _, err := ParseDNSServers(input); err == nil {
			t.Errorf("ParseDNSServers(%q) should fail", input)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	diskless := validConfig()
	diskless.BlockDevice, diskless.PartNum, diskless.PartNumPrefix = "", 0, ""
	if err := diskless.Validate(); err != nil {
		t.Fatalf("diskless config rejected: %v", err)
	}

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
		{"nvme prefix missing", func(c *Config) { c.BlockDevice, c.PartNumPrefix = "nvme0n1", "" }, "invalid partition prefix"},
		{"sda prefix wrong", func(c *Config) { c.PartNumPrefix = "p" }, "invalid partition prefix"},
		{"netdev required", func(c *Config) { c.NetDev = "" }, "network device is required"},
		{"wifi missing ssid", func(c *Config) { c.WiFiEnabled, c.WiFiSSID = true, "" }, "wifi SSID is required"},
		{"governor required", func(c *Config) { c.CpuGovernor = "" }, "cpu governor is required"},
		{"governor syntax", func(c *Config) { c.CpuGovernor = "userspace;rm" }, "invalid cpu governor"},
		{"governor not offered", func(c *Config) { c.CpuGovernor = "definitely-not-a-governor" }, "invalid cpu governor"},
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
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() error = %v, want substring %q", err, tc.want)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || len(ve.Problems) == 0 {
				t.Errorf("error = %T, want *ValidationError", err)
			}
		})
	}

	cfg := validConfig()
	cfg.Hostname, cfg.Username = "", ""
	var ve *ValidationError
	if err := cfg.Validate(); !errors.As(err, &ve) || len(ve.Problems) < 2 {
		t.Errorf("multiple problems not aggregated: %v", err)
	}

	options := []string{"powersave", "performance"}
	if err := ValidateCPUGovernor("powersave", options); err != nil {
		t.Errorf("offered governor rejected: %v", err)
	}
	if err := ValidateCPUGovernor("schedutil", options); err == nil || !strings.Contains(err.Error(), "choose one of") {
		t.Errorf("unoffered governor error = %v", err)
	}
}

func TestParametersPathAndLoad(t *testing.T) {
	home := setupConfigHome(t)
	path := filepath.Join(home, ".zerno", "parameters.json")
	eq(t, "ParametersPath", ParametersPath(), path)

	cfg, gotPath, exists, err := LoadForEdit()
	if err != nil || cfg != nil || exists || gotPath != path {
		t.Fatalf("missing LoadForEdit = cfg:%v path:%q exists:%v err:%v", cfg, gotPath, exists, err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("LoadForEdit created missing file: %v", statErr)
	}
	if _, err := Load(); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Errorf("Load() missing error = %v, want os.ErrNotExist + path", err)
	}

	malformed := `{"Hostname": "broken"`
	writeTestFile(t, path, malformed)
	cfg, gotPath, exists, err = LoadForEdit()
	if cfg != nil || gotPath != path || !exists || !errors.Is(err, ErrInvalidJSON) ||
		!strings.Contains(err.Error(), path) {
		t.Errorf("malformed LoadForEdit = cfg:%v path:%q exists:%v err:%v", cfg, gotPath, exists, err)
	}
	if data, _ := os.ReadFile(path); string(data) != malformed {
		t.Errorf("malformed file modified: %q", data)
	}
	if _, err := Load(); !errors.Is(err, ErrInvalidJSON) || !strings.Contains(err.Error(), path) {
		t.Errorf("Load() malformed error = %v", err)
	}
	writeTestFile(t, path, `{"Hostname": 5}`)
	if _, _, _, err := LoadForEdit(); !errors.Is(err, ErrInvalidJSON) {
		t.Errorf("wrong-type JSON error = %v, want ErrInvalidJSON", err)
	}

	t.Run("read error", func(t *testing.T) {
		home := setupConfigHome(t)
		dirPath := filepath.Join(home, ".zerno", "parameters.json")
		if err := os.MkdirAll(dirPath, 0755); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := LoadForEdit(); err == nil || errors.Is(err, ErrInvalidJSON) ||
			!strings.Contains(err.Error(), dirPath) {
			t.Errorf("directory read error = %v", err)
		}
	})

	t.Run("invalid fields editable but rejected by Load", func(t *testing.T) {
		home := setupConfigHome(t)
		p := filepath.Join(home, ".zerno", "parameters.json")
		writeTestFile(t, p, `{"Hostname":"","Username":"user","Timezone":"UTC","NetDev":"","WiFiEnabled":true}`)
		cfg, _, exists, err := LoadForEdit()
		if err != nil || !exists || cfg.Hostname != "" || !cfg.WiFiEnabled {
			t.Fatalf("LoadForEdit = cfg:%+v exists:%v err:%v", cfg, exists, err)
		}
		if err := cfg.Validate(); err == nil {
			t.Fatal("invalid draft passed Validate")
		}
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), p) ||
			!strings.Contains(err.Error(), "hostname is required") {
			t.Errorf("Load() error = %v, want path + reason", err)
		}
	})

	t.Run("legacy optional keys", func(t *testing.T) {
		home := setupConfigHome(t)
		p := filepath.Join(home, ".zerno", "parameters.json")
		raw := fmt.Sprintf(`{"BlockDevice":"sda","PartNum":2,"PartNumPrefix":"","Timezone":"UTC","Hostname":"legacyhost","Username":"legacyuser","UserID":1000,"UserGID":1000,"NetDev":"enp0s3","CpuGovernor":%q}`, validConfig().CpuGovernor)
		writeTestFile(t, p, raw)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() legacy error = %v", err)
		}
		if cfg.SecureBoot || cfg.Steam || cfg.Qemu || cfg.WiFiEnabled ||
			cfg.DnsServers != nil || cfg.SwapSizePercent != 0 ||
			cfg.VoiceToText != "" || cfg.NetDevISO != "" {
			t.Errorf("legacy defaults not zero: %+v", cfg)
		}
	})
}

func TestSaveTo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", ".zerno")
	path := filepath.Join(dir, "parameters.json")
	cfg := validConfig()
	cfg.WiFiEnabled, cfg.WiFiSSID, cfg.WiFiPassword = true, "Home Network", "hunter2"
	if err := cfg.SaveTo(path); err != nil {
		t.Fatalf("SaveTo error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "saved mode", info.Mode().Perm(), os.FileMode(0640))
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "parameters.json" {
		t.Errorf("unexpected leftover files: %v err=%v", entries, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.WiFiPassword != "hunter2" || loaded.Hostname != cfg.Hostname ||
		loaded.BlockDevice != cfg.BlockDevice || loaded.PartNum != 2 {
		t.Errorf("saved config mismatch: %+v", loaded)
	}

	// Replacing relaxes stale permissions back to 0640 and drops old content.
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	updated := validConfig()
	updated.Hostname = "updated-host"
	if err := updated.SaveTo(path); err != nil {
		t.Fatalf("SaveTo replace error = %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0640 {
		t.Errorf("replaced mode = %v err=%v", info, err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "updated-host") ||
		strings.Contains(string(data), "Home Network") {
		t.Errorf("replacement content = %s", data)
	}
}

func TestSaveToValidationFailurePreservesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "parameters.json")
	writeTestFile(t, path, `{"old": true}`)
	invalid := validConfig()
	invalid.Hostname = ""
	if err := invalid.SaveTo(path); err == nil {
		t.Fatal("SaveTo accepted invalid config")
	}
	if got, _ := os.ReadFile(path); string(got) != `{"old": true}` {
		t.Errorf("existing file changed on validation failure: %q", got)
	}

	newPath := filepath.Join(dir, "new", "parameters.json")
	if err := invalid.SaveTo(newPath); err == nil {
		t.Fatal("SaveTo accepted invalid config at new path")
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Errorf("SaveTo created file on validation failure: %v", err)
	}
}

func TestSaveToWriteError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	writeTestFile(t, blocker, "not a directory")
	if err := validConfig().SaveTo(filepath.Join(blocker, "parameters.json")); err == nil {
		t.Fatal("SaveTo under a regular file should fail")
	}
	var nilCfg *Config
	if err := nilCfg.SaveTo(filepath.Join(t.TempDir(), "parameters.json")); err == nil {
		t.Fatal("nil SaveTo should fail")
	}
}

func TestValidateBootstrap(t *testing.T) {
	okUEFI := func() error { return nil }
	okDisks := func() ([]DiskInfo, error) { return []DiskInfo{{Name: "sda"}}, nil }
	if err := validConfig().validateBootstrap(0, okUEFI, okDisks); err != nil {
		t.Fatalf("valid bootstrap config rejected: %v", err)
	}

	diskless := validConfig()
	diskless.BlockDevice, diskless.PartNum, diskless.PartNumPrefix = "", 0, ""
	wrongPart := validConfig()
	wrongPart.PartNum = 1
	missingDisk := validConfig()
	missingDisk.BlockDevice = "sdb"
	nvme := validConfig()
	nvme.BlockDevice, nvme.PartNumPrefix = "nvme0n1", ""

	cases := []struct {
		name  string
		cfg   *Config
		euid  int
		uefi  func() error
		disks func() ([]DiskInfo, error)
		want  string
	}{
		{"non-root", validConfig(), 1000, okUEFI, okDisks, "requires root"},
		{"UEFI missing", validConfig(), 0, func() error { return errors.New("UEFI missing") }, okDisks, "UEFI missing"},
		{"diskless", diskless, 0, okUEFI, okDisks, "target disk is required"},
		{"wrong partition", wrongPart, 0, okUEFI, okDisks, "partition number must be 2"},
		{"missing disk", missingDisk, 0, okUEFI, okDisks, "does not exist"},
		{"detect failure", validConfig(), 0, okUEFI, func() ([]DiskInfo, error) { return nil, errors.New("lsblk failed") }, "lsblk failed"},
		{"prefix mismatch", nvme, 0, okUEFI, okDisks, "invalid partition prefix"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.validateBootstrap(tc.euid, tc.uefi, tc.disks)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validateBootstrap error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateSync(t *testing.T) {
	okLookup := func(username string) (int, int, bool) {
		if username == "user" {
			return 1000, 1000, true
		}
		return 0, 0, false
	}
	diskless := validConfig()
	diskless.BlockDevice, diskless.PartNum, diskless.PartNumPrefix = "", 0, ""
	if err := diskless.validateSync(0, okLookup); err != nil {
		t.Fatalf("diskless sync rejected: %v", err)
	}

	missingUser := validConfig()
	missingUser.Username = "ghost"
	uidMismatch := validConfig()
	uidMismatch.UserID = 1001
	gidMismatch := validConfig()
	gidMismatch.UserGID = 1001
	invalidCommon := validConfig()
	invalidCommon.Hostname = ""

	cases := []struct {
		name string
		cfg  *Config
		euid int
		want string
	}{
		{"non-root", diskless, 1000, "requires root"},
		{"missing user", missingUser, 0, "does not exist"},
		{"uid mismatch", uidMismatch, 0, "UID:GID 1000:1000"},
		{"gid mismatch", gidMismatch, 0, "UID:GID 1000:1000"},
		{"common validation", invalidCommon, 0, "hostname is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.validateSync(tc.euid, okLookup)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validateSync error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestDetectHelpers(t *testing.T) {
	dir := t.TempDir()
	eq(t, "isArchISO(existing)", isArchISO(dir), true)
	eq(t, "isArchISO(missing)", isArchISO(filepath.Join(dir, "missing")), false)
	if err := checkUEFIAt(dir); err != nil {
		t.Errorf("checkUEFIAt(existing) = %v", err)
	}
	if err := checkUEFIAt(filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "UEFI") {
		t.Errorf("checkUEFIAt(missing) = %v, want UEFI error", err)
	}

	if _, _, ok := LookupUserIDs(""); ok {
		t.Error("LookupUserIDs empty username should fail")
	}
	if _, _, ok := LookupUserIDs("definitely-no-such-user-zerno"); ok {
		t.Error("LookupUserIDs nonexistent user should succeed?")
	}
	if u, err := user.Current(); err == nil {
		if uid, gid, ok := LookupUserIDs(u.Username); !ok || uid < 0 || gid < 0 {
			t.Errorf("LookupUserIDs(%q) = %d:%d ok=%v", u.Username, uid, gid, ok)
		}
	}

	opts := GovernorOptions()
	if len(opts) == 0 {
		t.Fatal("GovernorOptions returned empty list")
	}
	if slices.Contains(opts, "powersave") && opts[0] != "powersave" {
		t.Errorf("GovernorOptions = %v, want powersave first", opts)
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
	eqSlice(t, "ListDisks", disks, []DiskInfo{
		{Name: "nvme0n1", Size: "931.5G", Model: "Samsung SSD"},
		{Name: "sda", Size: "500G", Model: ""},
	})
}

func TestResolvePersistentNetDev(t *testing.T) {
	bin := t.TempDir()
	udevadm := filepath.Join(bin, "udevadm")
	if err := os.WriteFile(udevadm, []byte("#!/bin/sh\necho 'ID_NET_NAME_PATH=wlp2s0'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got, err := ResolvePersistentNetDev("wlan0"); err != nil || got != "wlp2s0" {
		t.Errorf("ResolvePersistentNetDev = %q, %v; want wlp2s0", got, err)
	}
	if err := os.WriteFile(udevadm, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePersistentNetDev("wlan0"); err == nil || !strings.Contains(err.Error(), "failed to resolve persistent interface name") {
		t.Errorf("empty udevadm error = %v", err)
	}
}
