package ui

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

func validDraft() *config.Config {
	return &config.Config{
		Hostname:        "oldhost",
		Username:        "user",
		UserID:          1000,
		UserGID:         1000,
		Timezone:        "UTC",
		NetDev:          "enp0s3",
		NetDevISO:       "eth0",
		CpuGovernor:     "powersave",
		SwapSizePercent: 60,
		DnsServers:      append([]string{}, config.DNSServersDefault...),
	}
}

func stubDetection(t *testing.T) {
	t.Helper()
	oldSwap := recommendedSwapPercent
	oldLookup := lookupUserIDs
	oldDisks := listDisks
	oldIfaces := listNetworkInterfaces
	oldResolve := resolvePersistentNetDev
	oldGov := governorOptions
	t.Cleanup(func() {
		recommendedSwapPercent = oldSwap
		lookupUserIDs = oldLookup
		listDisks = oldDisks
		listNetworkInterfaces = oldIfaces
		resolvePersistentNetDev = oldResolve
		governorOptions = oldGov
	})
	recommendedSwapPercent = func() (int, error) { return 60, nil }
	lookupUserIDs = func(string) (int, int, bool) { return 0, 0, false }
	listDisks = func() ([]config.DiskInfo, error) { return nil, nil }
	listNetworkInterfaces = func() ([]string, error) { return nil, nil }
	resolvePersistentNetDev = func(dev string) (string, error) { return dev, nil }
	governorOptions = func() []string { return []string{"powersave", "performance"} }
}

func inputLines(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

func runEditorTest(t *testing.T, draft *config.Config, path, input string, pw PasswordPrompt) (Result, error, string) {
	t.Helper()
	if draft == nil {
		draft = validDraft()
	}
	if pw == nil {
		pw = func(string) (string, error) { return "", nil }
	}
	var out bytes.Buffer
	res, err := RunConfig(draft, Options{
		In:             strings.NewReader(input),
		Out:            &out,
		Path:           path,
		PasswordPrompt: pw,
	})
	return res, err, out.String()
}

func loadConfigFile(t *testing.T, path string) *config.Config {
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

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("input failure") }

func TestRunConfigEditAndSave(t *testing.T) {
	stubDetection(t)
	path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
	draft := validDraft()
	draft.WiFiPassword = "keepsecret"

	input := inputLines(
		"newhost", // Hostname
		"",        // Username
		"",        // Timezone
		"",        // Target disk
		"0",       // Swap (disabled)
		"y",       // Secure Boot
		"",        // Interface
		"",        // DNS
		"",        // CPU governor
		"",        // Voice dictation
		"y",       // Steam
		"",        // QEMU/KVM
		"",        // Confirm save
	)
	res, err, out := runEditorTest(t, draft, path, input, nil)
	if err != nil || res != ResultSaved {
		t.Fatalf("result=%v err=%v out=%s", res, err, out)
	}
	loaded := loadConfigFile(t, path)
	if loaded.Hostname != "newhost" || loaded.SwapSizePercent != 0 ||
		!loaded.SecureBoot || !loaded.Steam || loaded.Qemu {
		t.Errorf("saved config = %+v", loaded)
	}
	if loaded.WiFiPassword != "keepsecret" {
		t.Errorf("WiFiPassword = %q, want preserved", loaded.WiFiPassword)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Errorf("saved mode = %o, want 0640", info.Mode().Perm())
	}
	for _, want := range []string{"zerno configuration", "recommended 60"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %s", want, out)
		}
	}
	for _, want := range []string{"Configuration to save", `"WiFiPassword": "********"`, "Save this configuration?"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "keepsecret") {
		t.Error("output leaked preserved password")
	}
}

func TestRunConfigConfirmationCancel(t *testing.T) {
	stubDetection(t)
	path := filepath.Join(t.TempDir(), "parameters.json")
	draft := validDraft()
	draft.WiFiPassword = "topsecret"

	input := inputLines(
		"", "", "", "", "", "", "", "", "", "", "", "", // Fields
		"n", // Cancel confirmation
	)
	res, err, out := runEditorTest(t, draft, path, input, nil)
	if err != nil || res != ResultDiscarded {
		t.Fatalf("result=%v err=%v out=%s", res, err, out)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("cancelled confirmation created config: %v", statErr)
	}
	if strings.Contains(out, "topsecret") {
		t.Error("output leaked password")
	}
	if !strings.Contains(out, "Configuration to save") || !strings.Contains(out, "Save this configuration?") {
		t.Errorf("confirmation preview missing: %s", out)
	}
}

func TestConfirmLine(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  bool
	}{
		{"enter", "\n", true},
		{"yes", "yes\n", true},
		{"no", "n\n", false},
		{"escape word", "esc\n", false},
		{"escape key", "\x1b\n", false},
		{"ctrl-c", "\x03\n", false},
		{"ctrl-d", "\x04\n", false},
		{"retry", "wat\n\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			p := &prompter{in: newLineReader(strings.NewReader(tc.input)), out: &out}
			got, err := p.confirm("confirm: ")
			if err != nil || got != tc.want {
				t.Fatalf("confirm = %v, %v; want %v (out=%s)", got, err, tc.want, out.String())
			}
			if !strings.HasPrefix(out.String(), "> confirm: ") {
				t.Errorf("confirm prompt missing marker: %q", out.String())
			}
		})
	}
}

func TestPromptMarkerAndColor(t *testing.T) {
	p := &prompter{}
	if got := p.promptLabel("Hostname", "oldhost", ""); got != "> Hostname [oldhost]: " {
		t.Errorf("plain prompt = %q", got)
	}
	p.color = true
	want := ansiPrompt + ">" + ansiReset + " Hostname " + ansiValue + "[oldhost]" + ansiReset + ": "
	if got := p.promptLabel("Hostname", "oldhost", ""); got != want {
		t.Errorf("colored prompt = %q, want %q", got, want)
	}
	if got := p.marker(); got != ansiPrompt+">"+ansiReset {
		t.Errorf("colored marker = %q", got)
	}
	t.Setenv("TERM", "xterm-256color")
	if colorEnabled(&bytes.Buffer{}) {
		t.Error("non-terminal output must not enable color")
	}
}

func TestRunConfigNewDraftMissingFile(t *testing.T) {
	stubDetection(t)
	recommendedSwapPercent = func() (int, error) { return 100, nil }
	listDisks = func() ([]config.DiskInfo, error) {
		return []config.DiskInfo{{Name: "nvme0n1", Size: "1T", Model: "Samsung SSD"}}, nil
	}
	listNetworkInterfaces = func() ([]string, error) { return []string{"wlan0"}, nil }
	resolvePersistentNetDev = func(dev string) (string, error) {
		if dev == "wlan0" {
			return "wlp2s0", nil
		}
		return "", errors.New("unexpected interface")
	}
	path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
	draft := config.NewDraft()
	draft.SwapSizePercent = 100

	pw := func(msg string) (string, error) {
		if msg != "> WiFi password [not set (open network)]: " {
			t.Errorf("password prompt message = %q", msg)
		}
		return "pw123", nil
	}
	input := inputLines(
		"",        // Hostname
		"",        // Username
		"",        // Timezone
		"1",       // Target disk
		"",        // Swap
		"",        // Secure Boot
		"1",       // Interface (wlan0)
		"HomeNet", // WiFi SSID
		"",        // DNS
		"",        // CPU governor
		"",        // Voice dictation
		"y",       // Steam
		"",        // QEMU/KVM
		"",        // Confirm save
	)
	res, err, out := runEditorTest(t, draft, path, input, pw)
	if err != nil || res != ResultSaved {
		t.Fatalf("result=%v err=%v out=%s", res, err, out)
	}
	loaded := loadConfigFile(t, path)
	if loaded.BlockDevice != "nvme0n1" || loaded.PartNum != 2 || loaded.PartNumPrefix != "p" {
		t.Errorf("disk fields = %q/%d/%q", loaded.BlockDevice, loaded.PartNum, loaded.PartNumPrefix)
	}
	if loaded.NetDevISO != "wlan0" || loaded.NetDev != "wlp2s0" || !loaded.WiFiEnabled {
		t.Errorf("interface fields = iso:%q net:%q wifi:%v", loaded.NetDevISO, loaded.NetDev, loaded.WiFiEnabled)
	}
	if loaded.WiFiSSID != "HomeNet" || loaded.WiFiPassword != "pw123" {
		t.Errorf("wifi fields = %q/%q", loaded.WiFiSSID, loaded.WiFiPassword)
	}
	if loaded.SwapSizePercent != 100 || !loaded.Steam {
		t.Errorf("swap/steam = %d/%v", loaded.SwapSizePercent, loaded.Steam)
	}
	for _, want := range []string{"nvme0n1", "Samsung SSD", "wlan0 (WiFi)", "recommended 100"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %s", want, out)
		}
	}
	if !strings.Contains(out, "Secure Boot [false] (y/n)") ||
		!strings.Contains(out, "> Secure Boot [false] (y/n): ") ||
		!strings.Contains(out, "> Target disk [not selected] (number): ") ||
		!strings.Contains(out, "Interfaces:") ||
		strings.Contains(out, "(y/n) [false]") ||
		strings.Contains(out, "(number) [") {
		t.Errorf("inconsistent prompt formatting: %s", out)
	}
	if strings.Contains(out, "pw123") || strings.Contains(out, "GiB") {
		t.Errorf("unexpected output content: %s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("non-terminal output contains ANSI escapes: %q", out)
	}
}

func TestRunConfigDiscardReadErrorsAndSaveFailure(t *testing.T) {
	stubDetection(t)

	t.Run("EOF after edit leaves file unchanged", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		old := `{"Hostname":"keep"}`
		if err := os.WriteFile(path, []byte(old), 0644); err != nil {
			t.Fatal(err)
		}
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, path, "changed\n", nil)
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if !strings.Contains(out, "zerno configuration") {
			t.Errorf("missing prompt header: %s", out)
		}
		if draft.Hostname != "changed" {
			t.Errorf("draft hostname = %q, want changed", draft.Hostname)
		}
		got, _ := os.ReadFile(path)
		if string(got) != old {
			t.Errorf("discard modified file: %q", got)
		}
	})

	t.Run("EOF missing file does not create", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
		res, err, _ := runEditorTest(t, nil, path, "", nil)
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("EOF created config: %v", statErr)
		}
	})

	t.Run("read error returns error and does not write", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		var out bytes.Buffer
		res, err := RunConfig(validDraft(), Options{
			In:   errReader{},
			Out:  &out,
			Path: path,
		})
		if err == nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("read error created config: %v", statErr)
		}
	})

	t.Run("save failure returns error", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(blocker, "parameters.json")
		input := strings.Repeat("\n", 13)
		res, err, _ := runEditorTest(t, validDraft(), path, input, nil)
		if err == nil || res != ResultDiscarded || !strings.Contains(err.Error(), "save configuration") {
			t.Fatalf("result=%v err=%v", res, err)
		}
	})

	t.Run("nil draft", func(t *testing.T) {
		if _, err := RunConfig(nil, Options{}); err == nil {
			t.Fatal("nil draft should fail")
		}
	})
}

func TestRunConfigInvalidInputRetries(t *testing.T) {
	stubDetection(t)
	path := filepath.Join(t.TempDir(), "parameters.json")
	draft := validDraft()
	input := inputLines(
		"bad host", "newhost", // Hostname
		"",           // Username
		"",           // Timezone
		"",           // Target disk
		"150", "40%", // Swap
		"maybe", "y", // Secure Boot
		"",                        // Interface
		"bad", "1.1.1.1, 8.8.8.8", // DNS
		"bogus", "performance", // CPU governor
		"huge", "small", // Voice dictation
		"maybe", "n", // Steam
		"", // QEMU/KVM
		"", // Confirm save
	)
	res, err, out := runEditorTest(t, draft, path, input, nil)
	if err != nil || res != ResultSaved {
		t.Fatalf("result=%v err=%v out=%s", res, err, out)
	}
	loaded := loadConfigFile(t, path)
	if loaded.Hostname != "newhost" || loaded.SwapSizePercent != 40 ||
		!loaded.SecureBoot || loaded.CpuGovernor != "performance" ||
		loaded.VoiceToText != "small" || loaded.Steam {
		t.Errorf("saved config = %+v", loaded)
	}
	if len(loaded.DnsServers) != 2 || loaded.DnsServers[0] != "1.1.1.1" || loaded.DnsServers[1] != "8.8.8.8" {
		t.Errorf("DnsServers = %v", loaded.DnsServers)
	}
	for _, want := range []string{
		"invalid hostname", "invalid swap size", "enter y or n",
		"invalid DNS server", "invalid cpu governor", "invalid voice dictation model",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}

	// Invalid values already loaded from disk cannot be kept with Enter.
	draft2 := validDraft()
	draft2.Hostname = ""
	input2 := inputLines("", "fixedhost", "", "", "", "", "", "", "", "", "", "", "", "")
	res, err, out = runEditorTest(t, draft2, filepath.Join(t.TempDir(), "parameters.json"), input2, nil)
	if err != nil || res != ResultSaved {
		t.Fatalf("invalid-current result=%v err=%v out=%s", res, err, out)
	}
	if !strings.Contains(out, "hostname is required") || draft2.Hostname != "fixedhost" {
		t.Errorf("invalid current hostname not corrected: host=%q out=%s", draft2.Hostname, out)
	}
}

func TestRunConfigPassword(t *testing.T) {
	stubDetection(t)
	wifiDraft := func() *config.Config {
		d := validDraft()
		d.NetDevISO = "wlan0"
		d.NetDev = "wlp2s0"
		d.WiFiEnabled = true
		d.WiFiSSID = "HomeNet"
		d.WiFiPassword = "oldpass"
		return d
	}
	// Prompts 1-8 are blank (through WiFi SSID), the password uses the masked
	// helper, prompts 9-13 are trailing blanks, then confirmation is blank.
	wifiInput := strings.Repeat("\n", 14)

	t.Run("Enter keeps current", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := wifiDraft()
		called := 0
		pw := func(msg string) (string, error) {
			called++
			if msg != "> WiFi password [********]: " {
				t.Errorf("message = %q", msg)
			}
			return "", nil
		}
		res, err, out := runEditorTest(t, draft, path, wifiInput, pw)
		if err != nil || res != ResultSaved || called != 1 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if strings.Contains(out, "oldpass") || !strings.Contains(out, config.MaskedPassword) {
			t.Errorf("password prompt output mask mismatch: %s", out)
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "oldpass" {
			t.Errorf("password = %q, want oldpass kept", loaded.WiFiPassword)
		}
	})

	t.Run("change writes new password", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := wifiDraft()
		called := 0
		pw := func(msg string) (string, error) {
			called++
			if msg != "> WiFi password [********]: " {
				t.Errorf("message = %q", msg)
			}
			return "newpass", nil
		}
		res, err, out := runEditorTest(t, draft, path, wifiInput, pw)
		if err != nil || res != ResultSaved || called != 1 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if strings.Contains(out, "oldpass") || strings.Contains(out, "newpass") {
			t.Error("output leaked password")
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "newpass" {
			t.Errorf("password = %q, want newpass", loaded.WiFiPassword)
		}
	})

	t.Run("helper error reports and preserves current", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := wifiDraft()
		called := 0
		pw := func(string) (string, error) {
			called++
			return "", errors.New("operation cancelled")
		}
		res, err, out := runEditorTest(t, draft, path, wifiInput, pw)
		if err != nil || res != ResultSaved || called != 1 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if !strings.Contains(out, "password prompt failed") || !strings.Contains(out, "operation cancelled") {
			t.Errorf("helper error not reported: %s", out)
		}
		if strings.Contains(out, "oldpass") {
			t.Error("output leaked old password")
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "oldpass" {
			t.Errorf("password = %q, want oldpass preserved", loaded.WiFiPassword)
		}
	})

	t.Run("ethernet skips password and preserves fields", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.WiFiSSID = "HomeNet"
		draft.WiFiPassword = "oldpass"
		called := 0
		pw := func(string) (string, error) {
			called++
			return "", nil
		}
		res, err, out := runEditorTest(t, draft, path, strings.Repeat("\n", 13), pw)
		if err != nil || res != ResultSaved || called != 0 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if strings.Contains(out, "oldpass") {
			t.Error("output leaked password")
		}
		loaded := loadConfigFile(t, path)
		if loaded.WiFiSSID != "HomeNet" || loaded.WiFiPassword != "oldpass" {
			t.Errorf("disabled wifi fields changed: %q/%q", loaded.WiFiSSID, loaded.WiFiPassword)
		}
	})
}

func TestRunConfigDNSModes(t *testing.T) {
	stubDetection(t)
	prefix := strings.Repeat("\n", 7) // prompts 1-7 blank
	suffix := strings.Repeat("\n", 5) // prompts 9-12 blank + confirm save

	t.Run("default", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.DnsServers = []string{}
		res, err, out := runEditorTest(t, draft, path, prefix+"d\n"+suffix, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		loaded := loadConfigFile(t, path)
		if len(loaded.DnsServers) != len(config.DNSServersDefault) {
			t.Errorf("default DNS = %v", loaded.DnsServers)
		}
	})

	t.Run("dhcp stores empty array", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, path, prefix+"h\n"+suffix, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), `"DnsServers": []`) {
			t.Errorf("DHCP config must save []: %s", raw)
		}
		loaded := loadConfigFile(t, path)
		if loaded.DnsServers == nil || len(loaded.DnsServers) != 0 {
			t.Errorf("DHCP DnsServers = %#v, want empty slice", loaded.DnsServers)
		}
	})
}

func TestRunConfigDiskInterfaceUserGovernorVoice(t *testing.T) {
	stubDetection(t)

	t.Run("disk select and clear", func(t *testing.T) {
		listDisks = func() ([]config.DiskInfo, error) {
			return []config.DiskInfo{
				{Name: "nvme0n1", Size: "1T", Model: "Samsung SSD"},
				{Name: "sda", Size: "500G", Model: ""},
			}, nil
		}
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		input := strings.Repeat("\n", 3) + "9\n1\n" + strings.Repeat("\n", 8) + "\n"
		res, err, out := runEditorTest(t, draft, path, input, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		for _, want := range []string{"nvme0n1", "Samsung SSD", "choose 0 for none or a disk number"} {
			if !strings.Contains(out, want) {
				t.Errorf("disk prompt output missing %q: %s", want, out)
			}
		}
		loaded := loadConfigFile(t, path)
		if loaded.BlockDevice != "nvme0n1" || loaded.PartNum != 2 || loaded.PartNumPrefix != "p" {
			t.Errorf("disk fields = %q/%d/%q", loaded.BlockDevice, loaded.PartNum, loaded.PartNumPrefix)
		}

		draft2 := validDraft()
		draft2.BlockDevice, draft2.PartNum, draft2.PartNumPrefix = "nvme0n1", 2, "p"
		path2 := filepath.Join(t.TempDir(), "parameters.json")
		input2 := strings.Repeat("\n", 3) + "0\n" + strings.Repeat("\n", 8) + "\n"
		res, err, out = runEditorTest(t, draft2, path2, input2, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("clear res=%v err=%v out=%s", res, err, out)
		}
		loaded2 := loadConfigFile(t, path2)
		if loaded2.BlockDevice != "" || loaded2.PartNum != 0 || loaded2.PartNumPrefix != "" {
			t.Errorf("disk not cleared: %+v", loaded2)
		}

		draft3 := validDraft()
		input3 := strings.Repeat("\n", 3) + "2\n" + strings.Repeat("\n", 8) + "\n"
		path3 := filepath.Join(t.TempDir(), "parameters.json")
		res, err, out = runEditorTest(t, draft3, path3, input3, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("sda res=%v err=%v out=%s", res, err, out)
		}
		if loaded3 := loadConfigFile(t, path3); loaded3.BlockDevice != "sda" || loaded3.PartNumPrefix != "" {
			t.Errorf("sda selection = %+v", loaded3)
		}
	})

	t.Run("disk detection failure preserves current", func(t *testing.T) {
		listDisks = func() ([]config.DiskInfo, error) { return nil, errors.New("lsblk exploded") }
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.BlockDevice, draft.PartNum = "sda", 2
		res, err, out := runEditorTest(t, draft, path, strings.Repeat("\n", 13), nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		if !strings.Contains(out, "lsblk exploded") {
			t.Errorf("detection error not displayed: %s", out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.BlockDevice != "sda" || loaded.PartNum != 2 || loaded.PartNumPrefix != "" {
			t.Errorf("detection failure overwrote disk: %+v", loaded)
		}
	})

	t.Run("interface selection ethernet and wifi", func(t *testing.T) {
		listNetworkInterfaces = func() ([]string, error) { return []string{"eth0", "wlan0"}, nil }
		resolvePersistentNetDev = func(dev string) (string, error) {
			switch dev {
			case "eth0":
				return "enp0s3", nil
			case "wlan0":
				return "wlp2s0", nil
			}
			return "", errors.New("unknown")
		}
		draft := validDraft()
		draft.NetDevISO = "wlan0"
		draft.NetDev = "wlp2s0"
		draft.WiFiEnabled = true
		draft.WiFiSSID = "HomeNet"
		draft.WiFiPassword = "secret"
		path := filepath.Join(t.TempDir(), "parameters.json")
		input := strings.Repeat("\n", 6) + "1\n" + strings.Repeat("\n", 6)
		res, err, out := runEditorTest(t, draft, path, input, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.NetDevISO != "eth0" || loaded.NetDev != "enp0s3" || loaded.WiFiEnabled {
			t.Errorf("ethernet selection = iso:%q net:%q wifi:%v", loaded.NetDevISO, loaded.NetDev, loaded.WiFiEnabled)
		}
		if loaded.WiFiSSID != "HomeNet" || loaded.WiFiPassword != "secret" {
			t.Errorf("ethernet selection erased wifi fields: %q/%q", loaded.WiFiSSID, loaded.WiFiPassword)
		}
		if strings.Contains(out, "secret") {
			t.Error("output leaked password")
		}

		draft2 := validDraft()
		draft2.WiFiEnabled = false
		path2 := filepath.Join(t.TempDir(), "parameters.json")
		input2 := strings.Repeat("\n", 6) + "9\n2\nHomeNet\n" + strings.Repeat("\n", 6)
		res, err, out = runEditorTest(t, draft2, path2, input2, func(string) (string, error) {
			return "wifi-pass", nil
		})
		if err != nil || res != ResultSaved {
			t.Fatalf("wifi res=%v err=%v out=%s", res, err, out)
		}
		loaded2 := loadConfigFile(t, path2)
		if loaded2.NetDevISO != "wlan0" || loaded2.NetDev != "wlp2s0" || !loaded2.WiFiEnabled {
			t.Errorf("wifi selection = iso:%q net:%q wifi:%v", loaded2.NetDevISO, loaded2.NetDev, loaded2.WiFiEnabled)
		}
		if loaded2.WiFiSSID != "HomeNet" || loaded2.WiFiPassword != "wifi-pass" {
			t.Errorf("wifi fields = %q/%q", loaded2.WiFiSSID, loaded2.WiFiPassword)
		}
		if strings.Contains(out, "wifi-pass") {
			t.Error("wifi output leaked password")
		}
	})

	t.Run("interface resolve failure preserves current", func(t *testing.T) {
		listNetworkInterfaces = func() ([]string, error) { return []string{"eth0", "wlan0"}, nil }
		resolvePersistentNetDev = func(dev string) (string, error) {
			if dev == "wlan0" {
				return "", errors.New("net_id returned nothing")
			}
			return dev, nil
		}
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		input := strings.Repeat("\n", 6) + "2\n\n" + strings.Repeat("\n", 6)
		res, err, out := runEditorTest(t, draft, path, input, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		if !strings.Contains(out, "net_id returned nothing") || strings.Contains(out, "error: error:") {
			t.Errorf("resolve error output wrong: %s", out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.NetDevISO != "eth0" || loaded.NetDev != "enp0s3" || loaded.WiFiEnabled {
			t.Errorf("resolve failure overwrote interface: %+v", loaded)
		}
	})

	t.Run("username resolves existing account IDs only", func(t *testing.T) {
		lookupUserIDs = func(name string) (int, int, bool) {
			switch name {
			case "alice":
				return 1500, 1501, true
			case "user":
				return 2000, 2001, true
			}
			return 0, 0, false
		}
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		input := "\nalice\n" + strings.Repeat("\n", 11)
		res, err, out := runEditorTest(t, draft, path, input, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.Username != "alice" || loaded.UserID != 1500 || loaded.UserGID != 1501 {
			t.Errorf("alice saved = user:%q ids:%d:%d", loaded.Username, loaded.UserID, loaded.UserGID)
		}

		path2 := filepath.Join(t.TempDir(), "parameters.json")
		draft2 := validDraft()
		input2 := "\nbob\n" + strings.Repeat("\n", 11)
		res, err, out = runEditorTest(t, draft2, path2, input2, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("bob res=%v err=%v out=%s", res, err, out)
		}
		loaded2 := loadConfigFile(t, path2)
		if loaded2.Username != "bob" || loaded2.UserID != 1000 || loaded2.UserGID != 1000 {
			t.Errorf("bob saved = user:%q ids:%d:%d", loaded2.Username, loaded2.UserID, loaded2.UserGID)
		}

		// Enter keeps the current username and IDs without re-resolving.
		path3 := filepath.Join(t.TempDir(), "parameters.json")
		draft3 := validDraft()
		res, err, out = runEditorTest(t, draft3, path3, strings.Repeat("\n", 13), nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("keep res=%v err=%v out=%s", res, err, out)
		}
		loaded3 := loadConfigFile(t, path3)
		if loaded3.Username != "user" || loaded3.UserID != 1000 || loaded3.UserGID != 1000 {
			t.Errorf("kept user = %q ids:%d:%d", loaded3.Username, loaded3.UserID, loaded3.UserGID)
		}
	})

	t.Run("governor and voice", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		input := strings.Repeat("\n", 8) + "performance\nsmall\n\n\n\n"
		res, err, out := runEditorTest(t, draft, path, input, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.CpuGovernor != "performance" || loaded.VoiceToText != "small" {
			t.Errorf("governor/voice = %q/%q, want performance/small", loaded.CpuGovernor, loaded.VoiceToText)
		}
		for _, want := range []string{"options: powersave, performance", "tiny/base/small/medium"} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q", want)
			}
		}

		path2 := filepath.Join(t.TempDir(), "parameters.json")
		draft2 := validDraft()
		draft2.VoiceToText = "tiny"
		input2 := strings.Repeat("\n", 9) + "0\n\n\n\n"
		res, err, out = runEditorTest(t, draft2, path2, input2, nil)
		if err != nil || res != ResultSaved {
			t.Fatalf("disable voice res=%v err=%v out=%s", res, err, out)
		}
		if loaded2 := loadConfigFile(t, path2); loaded2.VoiceToText != "" {
			t.Errorf("VoiceToText = %q, want empty", loaded2.VoiceToText)
		}
	})
}
