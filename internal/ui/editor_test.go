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

func flatTerminal() terminalInfo {
	return terminalInfo{width: 80, height: 24}
}

func stubUIDetection(t *testing.T) {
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

func runEditorTest(t *testing.T, draft, original *config.Config, path, input string, pw PasswordPrompt, term terminalInfo) (Result, error, string) {
	t.Helper()
	if draft == nil {
		draft = validDraft()
	}
	if original == nil {
		original = draft.Clone()
	}
	if pw == nil {
		pw = func(string) (string, error) { return "", nil }
	}
	var out bytes.Buffer
	res, err := runConfig(draft, original, Options{
		In:             strings.NewReader(input),
		Out:            &out,
		Path:           path,
		PasswordPrompt: pw,
	}, term)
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
func TestRunConfigEditAndSave(t *testing.T) {
	stubUIDetection(t)
	dir := t.TempDir()
	path := filepath.Join(dir, ".zerno", "parameters.json")

	draft := validDraft()
	draft.WiFiEnabled = true
	draft.WiFiSSID = "OldNetwork"
	draft.WiFiPassword = "old-secret"
	original := draft.Clone()

	var promptCalls []string
	pw := func(msg string) (string, error) {
		promptCalls = append(promptCalls, msg)
		return "new-secret", nil
	}
	input := strings.Join([]string{
		"1", "newhost",
		"6",
		"5", "2",
		"9", "1",
		"13",
		"s",
	}, "\n") + "\n"
	res, err, out := runEditorTest(t, draft, original, path, input, pw, flatTerminal())
	if err != nil {
		t.Fatalf("runConfig error = %v", err)
	}
	if res != ResultSaved {
		t.Fatalf("result = %v, want saved", res)
	}
	if len(promptCalls) != 1 || promptCalls[0] != WiFiPasswordPromptMessage {
		t.Errorf("password prompt calls = %#v, want fixed message", promptCalls)
	}
	if strings.Contains(out, "old-secret") || strings.Contains(out, "new-secret") {
		t.Errorf("editor output leaked password")
	}
	if !strings.Contains(out, config.MaskedPassword) {
		t.Errorf("editor output missing fixed password mask")
	}
	if !strings.Contains(out, "unsaved change") {
		t.Errorf("editor output missing modified marker")
	}

	loaded := loadConfigFile(t, path)
	if loaded.Hostname != "newhost" {
		t.Errorf("Hostname = %q, want newhost", loaded.Hostname)
	}
	if !loaded.SecureBoot {
		t.Error("SecureBoot = false, want true")
	}
	if loaded.SwapSizePercent != 0 {
		t.Errorf("SwapSizePercent = %d, want explicit 0", loaded.SwapSizePercent)
	}
	if loaded.WiFiPassword != "new-secret" {
		t.Errorf("WiFiPassword = %q, want new-secret", loaded.WiFiPassword)
	}
	if !loaded.Steam {
		t.Error("Steam = false, want true")
	}
	if loaded.WiFiSSID != "OldNetwork" {
		t.Errorf("WiFiSSID = %q, want preserved", loaded.WiFiSSID)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Errorf("saved mode = %o, want 0640", info.Mode().Perm())
	}

	if original.Hostname != "oldhost" || original.SecureBoot || original.SwapSizePercent != 60 ||
		original.WiFiPassword != "old-secret" || original.Steam {
		t.Errorf("original config was mutated: %+v", original)
	}
}

func TestRunConfigNewDraftMissingFile(t *testing.T) {
	stubUIDetection(t)
	listNetworkInterfaces = func() ([]string, error) { return []string{"wlan0"}, nil }
	resolvePersistentNetDev = func(dev string) (string, error) {
		if dev == "wlan0" {
			return "wlp2s0", nil
		}
		return "", errors.New("unexpected interface")
	}
	recommendedSwapPercent = func() (int, error) { return 100, nil }
	path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
	draft := config.NewDraft()
	draft.SwapSizePercent = 100
	draft.NetDev = ""
	draft.NetDevISO = ""
	draft.WiFiEnabled = false
	draft.WiFiSSID = ""
	draft.WiFiPassword = ""
	draft.Steam = false
	original := draft.Clone()

	pw := func(msg string) (string, error) {
		if msg != WiFiPasswordPromptMessage {
			t.Errorf("password prompt message = %q", msg)
		}
		return "pw123", nil
	}
	input := strings.Join([]string{
		"7", "1",
		"8", "HomeNet",
		"9", "1",
		"13",
		"s",
	}, "\n") + "\n"
	res, err, out := runEditorTest(t, draft, original, path, input, pw, flatTerminal())
	if err != nil {
		t.Fatalf("runConfig error = %v", err)
	}
	if res != ResultSaved {
		t.Fatalf("result = %v, want saved (output: %s)", res, out)
	}
	if !strings.Contains(out, "unsaved change") {
		t.Errorf("edited new draft should show unsaved change count")
	}
	firstPrompt := strings.Index(out, "  > ")
	if firstPrompt > 0 && strings.Contains(out[:firstPrompt], "unsaved change") {
		t.Errorf("new draft should start without unsaved changes")
	}
	if strings.Contains(out, "pw123") {
		t.Errorf("output leaked password")
	}
	if !strings.Contains(out, "100% of RAM (recommended)") {
		t.Errorf("new draft should show recommended swap percent, output=%s", out)
	}
	if strings.Contains(out, "GiB") {
		t.Errorf("output should not show GiB size preview")
	}

	loaded := loadConfigFile(t, path)
	if loaded.NetDevISO != "wlan0" || loaded.NetDev != "wlp2s0" || !loaded.WiFiEnabled {
		t.Errorf("interface fields = iso:%q net:%q wifi:%v", loaded.NetDevISO, loaded.NetDev, loaded.WiFiEnabled)
	}
	if loaded.WiFiSSID != "HomeNet" || loaded.WiFiPassword != "pw123" {
		t.Errorf("wifi fields = %q/%q", loaded.WiFiSSID, loaded.WiFiPassword)
	}
	if !loaded.Steam {
		t.Error("Steam should be enabled")
	}
	if loaded.SwapSizePercent != 100 {
		t.Errorf("new draft swap = %d, want explicit 100", loaded.SwapSizePercent)
	}
	if original.NetDev != "" || original.WiFiEnabled || original.WiFiPassword != "" || original.Steam {
		t.Errorf("original new draft mutated: %+v", original)
	}
}

func TestRunConfigDiscardEOFReadErrorReset(t *testing.T) {
	stubUIDetection(t)

	t.Run("quit existing file unchanged", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		old := `{"Hostname":"keep"}`
		if err := os.WriteFile(path, []byte(old), 0644); err != nil {
			t.Fatal(err)
		}
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "1\nchanged\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if !strings.Contains(out, "unsaved change") {
			t.Error("expected unsaved change marker before discard")
		}
		got, _ := os.ReadFile(path)
		if string(got) != old {
			t.Errorf("discard modified file: %q", got)
		}
	})

	t.Run("missing file quit does not create", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), ".zerno", "parameters.json")
		res, err, _ := runEditorTest(t, nil, nil, path, "q\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("quit created config: %v", err)
		}
	})

	t.Run("EOF after edit does not write", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, _ := runEditorTest(t, draft, draft.Clone(), path, "1\nchanged\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("EOF created config: %v", err)
		}
		if draft.Hostname != "changed" {
			t.Errorf("draft in memory = %q, want changed", draft.Hostname)
		}
	})

	t.Run("read error does not write", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		var out bytes.Buffer
		res, err := runConfig(validDraft(), nil, Options{
			In:             errReader{},
			Out:            &out,
			Path:           path,
			PasswordPrompt: func(string) (string, error) { return "", nil },
		}, flatTerminal())
		if err == nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("read error created config: %v", statErr)
		}
	})

	t.Run("reset defaults and discard", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.Hostname = "customhost"
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "1\ntemp\nr\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("result=%v err=%v", res, err)
		}
		if !strings.Contains(out, "dhost") {
			t.Errorf("reset did not redraw defaults, output=%s", out)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Errorf("reset/quit created config: %v", statErr)
		}
	})
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("input failure") }

func TestRunConfigInvalidInputAndFailedSaveKeepDraft(t *testing.T) {
	stubUIDetection(t)
	path := filepath.Join(t.TempDir(), "parameters.json")
	draft := validDraft()
	draft.NetDev = "" // invalid common field
	input := strings.Join([]string{
		"99",
		"1", "bad host", "newhost",
		"s",
		"q",
	}, "\n") + "\n"
	res, err, out := runEditorTest(t, draft, draft.Clone(), path, input, nil, flatTerminal())
	if err != nil || res != ResultDiscarded {
		t.Fatalf("result=%v err=%v", res, err)
	}
	for _, want := range []string{"invalid choice", "invalid hostname", "network device is required"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("failed save created file: %v", statErr)
	}
	if draft.Hostname != "newhost" {
		t.Errorf("draft lost edit after failed save: %q", draft.Hostname)
	}
}

func TestRunConfigPasswordKeepChangeClearAndErrors(t *testing.T) {
	stubUIDetection(t)

	newDraft := func() *config.Config {
		d := validDraft()
		d.WiFiEnabled = true
		d.WiFiSSID = "HomeNet"
		d.WiFiPassword = "oldpass"
		return d
	}

	t.Run("Enter keeps current", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := newDraft()
		called := 0
		pw := func(msg string) (string, error) {
			called++
			if msg != WiFiPasswordPromptMessage {
				t.Errorf("message = %q", msg)
			}
			return "", nil
		}
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "9\n1\ns\n", pw, flatTerminal())
		if err != nil || res != ResultSaved || called != 1 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if strings.Contains(out, "oldpass") {
			t.Error("output leaked old password")
		}
		if !strings.Contains(out, "Current: ********") {
			t.Errorf("password menu should show masked current value; output=%s", out)
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "oldpass" {
			t.Errorf("password = %q, want oldpass kept", loaded.WiFiPassword)
		}
	})

	t.Run("change writes new password", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := newDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "9\n1\ns\n", func(string) (string, error) {
			return "newpass", nil
		}, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if strings.Contains(out, "newpass") || strings.Contains(out, "oldpass") {
			t.Error("output leaked password")
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "newpass" {
			t.Errorf("password = %q, want newpass", loaded.WiFiPassword)
		}
	})

	t.Run("clear empties password", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := newDraft()
		called := 0
		pw := func(string) (string, error) {
			called++
			return "should-not-be-used", nil
		}
		res, err, _ := runEditorTest(t, draft, draft.Clone(), path, "9\n2\ns\n", pw, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if called != 0 {
			t.Errorf("clear invoked password prompt %d times", called)
		}
		if loaded := loadConfigFile(t, path); loaded.WiFiPassword != "" {
			t.Errorf("password = %q, want empty", loaded.WiFiPassword)
		}
	})

	t.Run("helper error preserves current password", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := newDraft()
		called := 0
		pw := func(string) (string, error) {
			called++
			return "", errors.New("operation cancelled")
		}
		// After the helper error the password menu stays open; Enter keeps the
		// current value, then the dashboard saves.
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "9\n1\n\ns\n", pw, flatTerminal())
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

	t.Run("disabled on ethernet preserves fields", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := newDraft()
		draft.WiFiEnabled = false
		called := 0
		pw := func(string) (string, error) {
			called++
			return "", nil
		}
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "8\n9\nq\n", pw, flatTerminal())
		if err != nil || res != ResultDiscarded || called != 0 {
			t.Fatalf("res=%v err=%v calls=%d", res, err, called)
		}
		if !strings.Contains(out, "WiFi SSID is disabled") || !strings.Contains(out, "WiFi password is disabled") {
			t.Errorf("disabled field errors missing: %s", out)
		}
		if strings.Contains(out, "oldpass") {
			t.Error("output leaked old password")
		}
		if draft.WiFiSSID != "HomeNet" || draft.WiFiPassword != "oldpass" {
			t.Errorf("disabled wifi fields changed: %q/%q", draft.WiFiSSID, draft.WiFiPassword)
		}
	})
}

func TestRunConfigSwapAndDNSMenus(t *testing.T) {
	stubUIDetection(t)

	t.Run("swap custom percent and invalid input", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "5\n3\n150\n40%\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		if !strings.Contains(out, "60% of RAM (recommended)") || strings.Contains(out, "GiB") {
			t.Errorf("swap dashboard display wrong: %s", out)
		}
		if !strings.Contains(out, "invalid swap size") {
			t.Errorf("invalid swap input error not shown")
		}
		loaded := loadConfigFile(t, path)
		if loaded.SwapSizePercent != 40 {
			t.Errorf("SwapSizePercent = %d, want 40", loaded.SwapSizePercent)
		}
	})

	t.Run("swap recommended and disabled store explicit values", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, _ := runEditorTest(t, draft, draft.Clone(), path, "5\n1\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("recommended res=%v err=%v", res, err)
		}
		if loaded := loadConfigFile(t, path); loaded.SwapSizePercent != 60 {
			t.Errorf("recommended SwapSizePercent = %d, want 60", loaded.SwapSizePercent)
		}

		path2 := filepath.Join(t.TempDir(), "parameters.json")
		draft2 := validDraft()
		res, err, _ = runEditorTest(t, draft2, draft2.Clone(), path2, "5\n2\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("disabled res=%v err=%v", res, err)
		}
		if loaded := loadConfigFile(t, path2); loaded.SwapSizePercent != 0 {
			t.Errorf("disabled SwapSizePercent = %d, want explicit 0", loaded.SwapSizePercent)
		}
	})

	t.Run("swap custom cancel without invalid choice error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "5\n3\n\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if strings.Contains(out, "invalid choice") {
			t.Errorf("cancel produced invalid choice error: %s", out)
		}
		if draft.SwapSizePercent != 60 {
			t.Errorf("cancelled custom swap changed draft: %d", draft.SwapSizePercent)
		}
	})

	t.Run("dns default dhcp custom", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		draft.DnsServers = []string{}
		res, err, _ := runEditorTest(t, draft, draft.Clone(), path, "10\n1\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("default res=%v err=%v", res, err)
		}
		loaded := loadConfigFile(t, path)
		if len(loaded.DnsServers) != len(config.DNSServersDefault) {
			t.Errorf("default DNS = %v", loaded.DnsServers)
		}

		path2 := filepath.Join(t.TempDir(), "parameters.json")
		draft2 := validDraft()
		res, err, _ = runEditorTest(t, draft2, draft2.Clone(), path2, "10\n2\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("dhcp res=%v err=%v", res, err)
		}
		raw, _ := os.ReadFile(path2)
		if !strings.Contains(string(raw), `"DnsServers": []`) {
			t.Errorf("DHCP config must save []: %s", raw)
		}
		loaded2 := loadConfigFile(t, path2)
		if loaded2.DnsServers == nil || len(loaded2.DnsServers) != 0 {
			t.Errorf("DHCP DnsServers = %#v, want empty slice", loaded2.DnsServers)
		}

		path3 := filepath.Join(t.TempDir(), "parameters.json")
		draft3 := validDraft()
		draft3.DnsServers = []string{}
		res, err, out := runEditorTest(t, draft3, draft3.Clone(), path3, "10\n3\nbad\n1.1.1.1, 8.8.8.8\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("custom res=%v err=%v out=%s", res, err, out)
		}
		if !strings.Contains(out, "invalid DNS server") {
			t.Errorf("invalid custom DNS error not shown")
		}
		loaded3 := loadConfigFile(t, path3)
		if len(loaded3.DnsServers) != 2 || loaded3.DnsServers[0] != "1.1.1.1" || loaded3.DnsServers[1] != "8.8.8.8" {
			t.Errorf("custom DnsServers = %v", loaded3.DnsServers)
		}
	})

	t.Run("dns custom cancel no invalid choice", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "10\n3\n\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if strings.Contains(out, "invalid choice") {
			t.Errorf("cancel produced invalid choice error: %s", out)
		}
	})
}

func TestRunConfigDiskInterfaceUserGovernorVoice(t *testing.T) {
	stubUIDetection(t)

	t.Run("disk select and clear", func(t *testing.T) {
		listDisks = func() ([]config.DiskInfo, error) {
			return []config.DiskInfo{
				{Name: "nvme0n1", Size: "1T", Model: "Samsung SSD"},
				{Name: "sda", Size: "500G", Model: ""},
			}, nil
		}
		path := filepath.Join(t.TempDir(), "parameters.json")
		draft := validDraft()
		res, err, out := runEditorTest(t, draft, draft.Clone(), path, "4\n1\ns\n", nil, flatTerminal())
		if err != nil || res != ResultSaved {
			t.Fatalf("res=%v err=%v out=%s", res, err, out)
		}
		if !strings.Contains(out, "nvme0n1") || !strings.Contains(out, "Samsung SSD") || !strings.Contains(out, "erases") {
			t.Errorf("disk menu output missing details/warning: %s", out)
		}
		loaded := loadConfigFile(t, path)
		if loaded.BlockDevice != "nvme0n1" || loaded.PartNum != 2 || loaded.PartNumPrefix != "p" {
			t.Errorf("disk fields = %q/%d/%q", loaded.BlockDevice, loaded.PartNum, loaded.PartNumPrefix)
		}

		// Selecting 0 clears disk fields; sda derives empty prefix.
		draft2 := validDraft()
		draft2.BlockDevice, draft2.PartNum, draft2.PartNumPrefix = "nvme0n1", 2, "p"
		res, err, _ = runEditorTest(t, draft2, draft2.Clone(), filepath.Join(t.TempDir(), "p.json"), "4\n0\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("clear res=%v err=%v", res, err)
		}
		if draft2.BlockDevice != "" || draft2.PartNum != 0 || draft2.PartNumPrefix != "" {
			t.Errorf("disk not cleared: %+v", draft2)
		}
		draft3 := validDraft()
		runEditorTest(t, draft3, draft3.Clone(), filepath.Join(t.TempDir(), "p.json"), "4\n2\nq\n", nil, flatTerminal())
		if draft3.BlockDevice != "sda" || draft3.PartNum != 2 || draft3.PartNumPrefix != "" {
			t.Errorf("sda selection = %+v", draft3)
		}
	})

	t.Run("disk detection failure preserves current", func(t *testing.T) {
		listDisks = func() ([]config.DiskInfo, error) { return nil, errors.New("lsblk exploded") }
		draft := validDraft()
		draft.BlockDevice, draft.PartNum = "sda", 2
		res, err, out := runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "4\n\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if !strings.Contains(out, "lsblk exploded") {
			t.Errorf("detection error not displayed")
		}
		if draft.BlockDevice != "sda" || draft.PartNum != 2 || draft.PartNumPrefix != "" {
			t.Errorf("detection failure overwrote disk: %+v", draft)
		}
	})

	t.Run("interface selection ethernet wifi and failure", func(t *testing.T) {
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
		draft.WiFiEnabled = true
		draft.WiFiSSID = "HomeNet"
		draft.WiFiPassword = "secret"
		res, err, out := runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "7\n1\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if draft.NetDevISO != "eth0" || draft.NetDev != "enp0s3" || draft.WiFiEnabled {
			t.Errorf("ethernet selection = iso:%q net:%q wifi:%v", draft.NetDevISO, draft.NetDev, draft.WiFiEnabled)
		}
		if draft.WiFiSSID != "HomeNet" || draft.WiFiPassword != "secret" {
			t.Errorf("ethernet selection erased wifi fields: %q/%q", draft.WiFiSSID, draft.WiFiPassword)
		}
		if strings.Contains(out, "secret") {
			t.Error("output leaked password")
		}
		if !strings.Contains(out, "disabled (Ethernet)") {
			t.Errorf("dashboard should show disabled wifi fields on ethernet")
		}

		draft2 := validDraft()
		draft2.WiFiEnabled = false
		draft2.WiFiSSID = ""
		runEditorTest(t, draft2, draft2.Clone(), filepath.Join(t.TempDir(), "p.json"), "7\n2\nq\n", nil, flatTerminal())
		if draft2.NetDevISO != "wlan0" || draft2.NetDev != "wlp2s0" || !draft2.WiFiEnabled {
			t.Errorf("wifi selection = iso:%q net:%q wifi:%v", draft2.NetDevISO, draft2.NetDev, draft2.WiFiEnabled)
		}

		draft3 := validDraft()
		resolvePersistentNetDev = func(dev string) (string, error) {
			if dev == "wlan0" {
				return "", errors.New("net_id returned nothing")
			}
			return dev, nil
		}
		res, err, out = runEditorTest(t, draft3, draft3.Clone(), filepath.Join(t.TempDir(), "p.json"), "7\n2\n\nq\n", nil, flatTerminal())
		if err != nil || res != ResultDiscarded {
			t.Fatalf("failure res=%v err=%v", res, err)
		}
		if !strings.Contains(out, "net_id returned nothing") {
			t.Errorf("resolve error not displayed")
		}
		if strings.Contains(out, "error: error:") {
			t.Errorf("double error prefix in output")
		}
		if draft3.NetDevISO != "eth0" || draft3.NetDev != "enp0s3" || draft3.WiFiEnabled {
			t.Errorf("resolve failure overwrote interface: %+v", draft3)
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
		draft := validDraft()
		runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "2\nalice\nq\n", nil, flatTerminal())
		if draft.Username != "alice" || draft.UserID != 1500 || draft.UserGID != 1501 {
			t.Errorf("alice draft = user:%q ids:%d:%d", draft.Username, draft.UserID, draft.UserGID)
		}
		draft2 := validDraft()
		runEditorTest(t, draft2, draft2.Clone(), filepath.Join(t.TempDir(), "p.json"), "2\nbob\nq\n", nil, flatTerminal())
		if draft2.Username != "bob" || draft2.UserID != 1000 || draft2.UserGID != 1000 {
			t.Errorf("bob draft = user:%q ids:%d:%d", draft2.Username, draft2.UserID, draft2.UserGID)
		}
		// Enter keeps the current username and IDs, even if the account exists.
		draft3 := validDraft()
		runEditorTest(t, draft3, draft3.Clone(), filepath.Join(t.TempDir(), "p.json"), "2\n\nq\n", nil, flatTerminal())
		if draft3.Username != "user" || draft3.UserID != 1000 || draft3.UserGID != 1000 {
			t.Errorf("enter kept draft = user:%q ids:%d:%d", draft3.Username, draft3.UserID, draft3.UserGID)
		}
	})

	t.Run("governor menu", func(t *testing.T) {
		governorOptions = func() []string { return []string{"powersave", "performance"} }
		draft := validDraft()
		runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "11\n2\nq\n", nil, flatTerminal())
		if draft.CpuGovernor != "performance" {
			t.Errorf("CpuGovernor = %q, want performance", draft.CpuGovernor)
		}
	})
}

func TestRunConfigGovernorAndVoiceSave(t *testing.T) {
	stubUIDetection(t)
	governorOptions = func() []string { return []string{"powersave", "performance"} }
	path := filepath.Join(t.TempDir(), "parameters.json")
	draft := validDraft()
	res, err, out := runEditorTest(t, draft, draft.Clone(), path, "11\n2\n12\n4\ns\n", nil, flatTerminal())
	if err != nil || res != ResultSaved {
		t.Fatalf("res=%v err=%v out=%s", res, err, out)
	}
	loaded := loadConfigFile(t, path)
	if loaded.CpuGovernor != "performance" || loaded.VoiceToText != "medium" {
		t.Errorf("governor/voice = %q/%q, want performance/medium", loaded.CpuGovernor, loaded.VoiceToText)
	}
	if !strings.Contains(out, "tiny") || !strings.Contains(out, "medium") {
		t.Errorf("voice menu choices missing")
	}

	// Disable voice again.
	path2 := filepath.Join(t.TempDir(), "parameters.json")
	draft2 := validDraft()
	draft2.VoiceToText = "tiny"
	res, err, _ = runEditorTest(t, draft2, draft2.Clone(), path2, "12\n0\ns\n", nil, flatTerminal())
	if err != nil || res != ResultSaved {
		t.Fatalf("disable voice res=%v err=%v", res, err)
	}
	if loaded := loadConfigFile(t, path2); loaded.VoiceToText != "" {
		t.Errorf("VoiceToText = %q, want empty", loaded.VoiceToText)
	}
}

func TestTerminalRenderingModesAndScrolling(t *testing.T) {
	stubUIDetection(t)

	t.Run("capable color and clear", func(t *testing.T) {
		term := terminalInfoFor(80, 24, true, func(key string) string {
			if key == "TERM" {
				return "xterm-256color"
			}
			return ""
		})
		draft := validDraft()
		draft.SecureBoot = true
		_, err, out := runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "q\n", nil, term)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"\x1b[H\x1b[2J", "\x1b[2m", "\x1b[32m", "\x1b[36m", "\x1b[0m", "zerno / configuration", "[x]"} {
			if !strings.Contains(out, want) {
				t.Errorf("color output missing %q", want)
			}
		}
		if !strings.Contains(out, "\x1b[36m  [1-14] edit") {
			t.Errorf("action/hint line is not cyan; output=%q", out)
		}
	})

	t.Run("NO_COLOR keeps clear but removes colors", func(t *testing.T) {
		term := terminalInfoFor(80, 24, true, func(key string) string {
			switch key {
			case "TERM":
				return "xterm-256color"
			case "NO_COLOR":
				return "1"
			}
			return ""
		})
		draft := validDraft()
		draft.SecureBoot = true
		_, err, out := runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "q\n", nil, term)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "\x1b[H\x1b[2J") {
			t.Error("NO_COLOR should still clear/home on capable terminal")
		}
		for _, forbidden := range []string{"\x1b[0m", "\x1b[2m", "\x1b[31m", "\x1b[32m", "\x1b[33m", "\x1b[36m"} {
			if strings.Contains(out, forbidden) {
				t.Errorf("NO_COLOR output contains SGR %q", forbidden)
			}
		}
		if !strings.Contains(out, "[x]") {
			t.Error("NO_COLOR output missing text state")
		}
	})

	t.Run("TERM=dumb is plain text", func(t *testing.T) {
		term := terminalInfoFor(80, 24, true, func(key string) string {
			if key == "TERM" {
				return "dumb"
			}
			return ""
		})
		_, err, out := runEditorTest(t, nil, nil, filepath.Join(t.TempDir(), "p.json"), "q\n", nil, term)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "\x1b") {
			t.Errorf("dumb terminal output contains escape sequences: %q", out)
		}
		if !strings.Contains(out, "zerno / configuration") {
			t.Error("dumb terminal output missing plain dashboard")
		}
	})

	t.Run("small terminal pages with p and n", func(t *testing.T) {
		term := terminalInfo{width: 60, height: 12}
		_, err, out := runEditorTest(t, nil, nil, filepath.Join(t.TempDir(), "p.json"), "n\nn\nq\n", nil, term)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"rows 1-8 of 18", "rows 9-16 of 18", "rows 11-18 of 18", "[p] prev  [n] next"} {
			if !strings.Contains(out, want) {
				t.Errorf("small terminal output missing %q", want)
			}
		}
	})

	t.Run("long value truncated with ellipsis", func(t *testing.T) {
		term := terminalInfo{width: 40, height: 24}
		draft := validDraft()
		draft.Hostname = strings.Repeat("a", 100)
		_, err, out := runEditorTest(t, draft, draft.Clone(), filepath.Join(t.TempDir(), "p.json"), "q\n", nil, term)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "...") {
			t.Errorf("long value not truncated with ellipsis")
		}
		for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if len([]rune(line)) > 40 {
				t.Errorf("line exceeds width 40 (%d): %q", len([]rune(line)), line)
			}
		}
	})

	t.Run("tiny terminal renders", func(t *testing.T) {
		term := terminalInfo{width: 20, height: 4}
		res, err, out := runEditorTest(t, nil, nil, filepath.Join(t.TempDir(), "p.json"), "q\n", nil, term)
		if err != nil || res != ResultDiscarded {
			t.Fatalf("res=%v err=%v", res, err)
		}
		if !strings.Contains(out, "  > ") {
			t.Errorf("tiny terminal missing prompt")
		}
	})
}

func TestDashboardDiskRowHidesBootstrapHints(t *testing.T) {
	stubUIDetection(t)
	renderRow := func(draft *config.Config) string {
		e := &editor{draft: draft, original: draft.Clone(), term: flatTerminal()}
		for _, row := range e.buildDashboardRows() {
			if row.fieldNum == 4 {
				return renderSpans(row.line.spans, 80, false)
			}
		}
		t.Fatal("target disk row not found")
		return ""
	}
	draft := validDraft()
	if got := renderRow(draft); !strings.Contains(got, "not selected") || strings.Contains(got, "bootstrap") {
		t.Errorf("empty target disk row = %q", got)
	}
	draft.BlockDevice = "nvme0n1"
	if got := renderRow(draft); !strings.Contains(got, "/dev/nvme0n1") || strings.Contains(got, "bootstrap") {
		t.Errorf("selected target disk row = %q", got)
	}
}

func TestRenderHelpers(t *testing.T) {
	// bodyCapacity reserves fixed header/status/actions/prompt lines and the
	// blank spacers used at 24+ rows.
	cases := map[int]int{
		24: 18,
		30: 24,
		23: 19,
		12: 8,
		5:  1,
		4:  1,
		1:  1,
	}
	for height, want := range cases {
		if got := bodyCapacity(height); got != want {
			t.Errorf("bodyCapacity(%d) = %d, want %d", height, got, want)
		}
	}

	if got := renderSpans([]span{{text: "abcdef"}}, 4, false); got != "a..." {
		t.Errorf("renderSpans truncate = %q, want a...", got)
	}
	if got := renderSpans([]span{{text: "abcdef"}}, 3, false); got != "abc" {
		t.Errorf("renderSpans tiny width = %q, want abc", got)
	}
	if got := renderSpans([]span{{text: "safe\x1b[31m\n\ttext"}}, 80, false); strings.Contains(got, "\x1b") || strings.Contains(got, "\n") {
		t.Errorf("sanitize/render leaked control chars: %q", got)
	}
	if got := renderSpans([]span{{text: "ok", style: sgrGreen}}, 80, true); !strings.Contains(got, "\x1b[32m") || !strings.Contains(got, "\x1b[0m") {
		t.Errorf("colored span = %q", got)
	}

	term := terminalInfoFor(0, 0, false, func(string) string { return "xterm" })
	if term.width != 80 || term.height != 24 || term.color || term.clear {
		t.Errorf("non-tty terminal fallback = %+v", term)
	}
	term = terminalInfoFor(0, 0, true, func(key string) string {
		if key == "TERM" {
			return "xterm"
		}
		return ""
	})
	if term.width != 80 || term.height != 24 || !term.color || !term.clear {
		t.Errorf("tty terminal defaults = %+v", term)
	}
}

func TestSwapAndDNSDisplayHelpers(t *testing.T) {
	if got := swapDisplayValue(60, 60, nil); got != "60% of RAM (recommended)" {
		t.Errorf("swapDisplayValue recommended = %q", got)
	}
	if got := swapDisplayValue(60, 60, errors.New("no meminfo")); got != "60% of RAM" {
		t.Errorf("swapDisplayValue rec error = %q", got)
	}
	if got := swapDisplayValue(0, 60, nil); got != "disabled (0%)" {
		t.Errorf("swapDisplayValue 0 = %q", got)
	}
	if got := swapDisplayValue(42, 60, nil); got != "42% of RAM" {
		t.Errorf("swapDisplayValue 42 = %q", got)
	}
	if strings.Contains(swapDisplayValue(42, 60, nil), "GiB") {
		t.Error("swap preview should not include GiB size")
	}
	for _, servers := range [][]string{nil, {}} {
		if got := displayDNS(servers); got != "DHCP (no DNS pinning)" {
			t.Errorf("displayDNS(%#v) = %q", servers, got)
		}
	}
	if got := displayDNS(config.DNSServersDefault); got != "default" {
		t.Errorf("displayDNS default = %q", got)
	}
	if got := displayDNS([]string{"1.1.1.1"}); got != "custom: 1.1.1.1" {
		t.Errorf("displayDNS custom = %q", got)
	}
}

func TestSystemPasswordPromptCommandAndIO(t *testing.T) {
	if got := trimPasswordOutput(" secret with spaces \n"); got != " secret with spaces " {
		t.Errorf("trimPasswordOutput = %q", got)
	}
	if got := trimPasswordOutput("two\n\n"); got != "two\n" {
		t.Errorf("trimPasswordOutput should strip only one trailing newline, got %q", got)
	}

	bin := t.TempDir()
	capture := filepath.Join(bin, "stdin-capture")
	script := `#!/bin/sh
if [ "$#" -ne 4 ] || [ "$1" != "--emoji=no" ] || [ "$2" != "--echo=masked" ] || [ "$3" != "--timeout=0" ] || [ "$4" != "WiFi password (Enter to keep current):" ]; then
  echo "bad args: $@" >&2
  exit 9
fi
cat > "` + capture + `"
echo "stderr-prompt" >&2
printf ' space pass \n'
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-ask-password"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = stderrW
	t.Cleanup(func() { os.Stderr = oldStderr })

	stdinPath := filepath.Join(bin, "stdin-input")
	if err := os.WriteFile(stdinPath, []byte("typed input\n"), 0644); err != nil {
		t.Fatal(err)
	}
	stdinFile, err := os.Open(stdinPath)
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = stdinFile
	t.Cleanup(func() {
		os.Stdin = oldStdin
		stdinFile.Close()
	})

	got, err := SystemPasswordPrompt(WiFiPasswordPromptMessage)
	stderrW.Close()
	os.Stderr = oldStderr
	stderrData := make([]byte, 256)
	n, _ := stderrR.Read(stderrData)
	stderrR.Close()

	if err != nil {
		t.Fatalf("SystemPasswordPrompt error = %v", err)
	}
	if got != " space pass " {
		t.Errorf("password output = %q, want only trailing newline stripped", got)
	}
	if string(stderrData[:n]) != "stderr-prompt\n" {
		t.Errorf("stderr not attached/forwarded: %q", stderrData[:n])
	}
	captured, err := os.ReadFile(capture)
	if err != nil || string(captured) != "typed input\n" {
		t.Errorf("stdin not attached: capture=%q err=%v", captured, err)
	}
}

func TestSystemPasswordPromptError(t *testing.T) {
	bin := t.TempDir()
	script := `#!/bin/sh
echo "helper failed" >&2
exit 3
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-ask-password"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = stderrW
	t.Cleanup(func() { os.Stderr = oldStderr })

	_, err = SystemPasswordPrompt(WiFiPasswordPromptMessage)
	stderrW.Close()
	os.Stderr = oldStderr
	stderrR.Close()
	if err == nil || !strings.Contains(err.Error(), "systemd-ask-password") || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("SystemPasswordPrompt error = %v, want wrapped exit status", err)
	}
}
