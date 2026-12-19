package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"zerno/internal/config"
)

// Detection seams used by field editors; overridden in tests.
var (
	lookupUserIDs           = config.LookupUserIDs
	recommendedSwapPercent  = config.RecommendedSwapPercent
	listDisks               = config.ListDisks
	listNetworkInterfaces   = config.ListNetworkInterfaces
	resolvePersistentNetDev = config.ResolvePersistentNetDev
	governorOptions         = config.GovernorOptions
)

type menuItem struct {
	key   string
	label string
}

func (e *editor) editField(n int) error {
	switch n {
	case 1:
		return e.editTextField("Hostname", e.draft.Hostname, config.ValidateHostname, func(v string) {
			e.draft.Hostname = v
		})
	case 2:
		return e.editUsername()
	case 3:
		return e.editTextField("Timezone", e.draft.Timezone, config.ValidateTimezone, func(v string) {
			e.draft.Timezone = v
		})
	case 4:
		return e.editDisk()
	case 5:
		return e.editSwap()
	case 6:
		e.draft.SecureBoot = !e.draft.SecureBoot
		return nil
	case 7:
		return e.editInterface()
	case 8:
		if !e.draft.WiFiEnabled {
			e.statusErr = "WiFi SSID is disabled for the current interface (select a WiFi interface to enable it)"
			return nil
		}
		return e.editTextField("WiFi SSID", e.draft.WiFiSSID, validateSSID, func(v string) {
			e.draft.WiFiSSID = strings.TrimSpace(v)
		})
	case 9:
		if !e.draft.WiFiEnabled {
			e.statusErr = "WiFi password is disabled for the current interface (select a WiFi interface to enable it)"
			return nil
		}
		return e.editPassword()
	case 10:
		return e.editDNS()
	case 11:
		return e.editGovernor()
	case 12:
		return e.editVoice()
	case 13:
		e.draft.Steam = !e.draft.Steam
		return nil
	case 14:
		e.draft.Qemu = !e.draft.Qemu
		return nil
	default:
		return fmt.Errorf("unknown field number %d", n)
	}
}

func normalizedValidator(fn func(string) error) func(string) (string, error) {
	return func(v string) (string, error) {
		if err := fn(v); err != nil {
			return "", err
		}
		return v, nil
	}
}

func validateSSID(v string) error {
	if strings.TrimSpace(v) == "" {
		return errors.New("wifi SSID is required")
	}
	return nil
}

func displayCurrent(v string) string {
	if v == "" {
		return "(not set)"
	}
	return v
}

func (e *editor) editTextField(title, current string, validate func(string) error, apply func(string)) error {
	value, canceled, err := e.promptValidated(
		title,
		displayCurrent(current),
		nil,
		"Enter keeps the current value.",
		normalizedValidator(validate),
	)
	if err != nil {
		return err
	}
	if canceled {
		return nil
	}
	apply(value)
	return nil
}

func (e *editor) editUsername() error {
	value, canceled, err := e.promptValidated(
		"Username",
		displayCurrent(e.draft.Username),
		nil,
		"Enter keeps the current value.",
		normalizedValidator(config.ValidateUsername),
	)
	if err != nil {
		return err
	}
	if canceled {
		return nil
	}
	e.draft.Username = value
	// Resolve an existing local account's UID/GID instead of assuming 1000.
	// If no account exists yet (fresh ArchISO), keep the current IDs (1000).
	if uid, gid, ok := lookupUserIDs(e.draft.Username); ok {
		e.draft.UserID = uid
		e.draft.UserGID = gid
	}
	return nil
}

func (e *editor) editDisk() error {
	disks, detectErr := listDisks()
	notes := []string{"WARNING: bootstrap erases all data on the selected disk."}
	switch {
	case detectErr != nil:
		notes = append(notes, "error: "+detectErr.Error())
	case len(disks) == 0:
		notes = append(notes, "No physical disks detected.")
	}
	items := []menuItem{{key: "0", label: "none (diskless sync config)"}}
	for i, disk := range disks {
		label := disk.Name
		if disk.Size != "" {
			label += "  " + disk.Size
		}
		model := disk.Model
		if model == "" {
			model = "unknown model"
		}
		label += "  " + model
		items = append(items, menuItem{key: strconv.Itoa(i + 1), label: label})
	}
	current := "not selected"
	if e.draft.BlockDevice != "" {
		current = "/dev/" + e.draft.BlockDevice
	}
	return e.runMenu("Target disk", current, notes, items, func(choice string) (string, bool, error) {
		if choice == "0" {
			e.draft.BlockDevice = ""
			e.draft.PartNum = 0
			e.draft.PartNumPrefix = ""
			return "", true, nil
		}
		idx, err := strconv.Atoi(choice)
		if err != nil || idx < 1 || idx > len(disks) {
			return fmt.Sprintf("choose 0 or a disk number 1-%d, or Enter to keep current", len(disks)), false, nil
		}
		disk := disks[idx-1]
		e.draft.BlockDevice = disk.Name
		e.draft.PartNum = 2
		e.draft.PartNumPrefix = config.PartitionPrefix(disk.Name)
		return "", true, nil
	})
}

func (e *editor) editSwap() error {
	notes := []string{"Editing does not resize an existing swapfile."}
	recommended := "recommended (unavailable)"
	if e.swapDefaultErr == nil {
		recommended = fmt.Sprintf("recommended (%d%% of RAM)", e.swapDefault)
	} else {
		notes = append(notes, "error: determine recommended swap: "+e.swapDefaultErr.Error())
	}
	items := []menuItem{
		{key: "1", label: recommended},
		{key: "2", label: "disabled (0%)"},
		{key: "3", label: "custom 0-100%"},
	}
	return e.runMenu("Swap", e.swapDisplay(), notes, items, func(choice string) (string, bool, error) {
		switch choice {
		case "1":
			if e.swapDefaultErr != nil {
				return "cannot determine recommended swap: " + e.swapDefaultErr.Error(), false, nil
			}
			e.draft.SwapSizePercent = e.swapDefault
			return "", true, nil
		case "2":
			e.draft.SwapSizePercent = 0
			return "", true, nil
		case "3":
			value, canceled, err := e.promptValidated(
				"Swap percentage",
				e.swapDisplay(),
				[]string{"Enter an integer from 0 to 100 (0 disables swap)."},
				"Enter cancels.",
				func(v string) (string, error) {
					v = strings.TrimSuffix(strings.TrimSpace(v), "%")
					pct, convErr := strconv.Atoi(v)
					if convErr != nil {
						return "", fmt.Errorf("invalid swap size %q: enter an integer from 0 to 100", v)
					}
					if err := config.ValidateSwapPercent(pct); err != nil {
						return "", err
					}
					return strconv.Itoa(pct), nil
				},
			)
			if err != nil {
				return "", false, err
			}
			if canceled {
				return "", true, nil
			}
			pct, _ := strconv.Atoi(value)
			e.draft.SwapSizePercent = pct
			return "", true, nil
		default:
			return "choose 1, 2, or 3, or Enter to keep current", false, nil
		}
	})
}

func (e *editor) editInterface() error {
	interfaces, detectErr := listNetworkInterfaces()
	var notes []string
	switch {
	case detectErr != nil:
		notes = append(notes, "error: "+detectErr.Error())
	case len(interfaces) == 0:
		notes = append(notes, "No network interfaces found.")
	}
	items := make([]menuItem, 0, len(interfaces))
	for i, name := range interfaces {
		kind := "Ethernet"
		if config.IsWirelessInterface(name) {
			kind = "WiFi"
		}
		items = append(items, menuItem{
			key:   strconv.Itoa(i + 1),
			label: fmt.Sprintf("%s (%s)", name, kind),
		})
	}
	return e.runMenu("Interface", e.interfaceDisplay(), notes, items, func(choice string) (string, bool, error) {
		idx, err := strconv.Atoi(choice)
		if err != nil || idx < 1 || idx > len(interfaces) {
			return fmt.Sprintf("choose an interface number 1-%d, or Enter to keep current", len(interfaces)), false, nil
		}
		selected := interfaces[idx-1]
		persistent, resolveErr := resolvePersistentNetDev(selected)
		if resolveErr != nil {
			return resolveErr.Error(), false, nil
		}
		e.draft.NetDevISO = selected
		e.draft.NetDev = persistent
		e.draft.WiFiEnabled = config.IsWirelessInterface(selected)
		return "", true, nil
	})
}

func (e *editor) editPassword() error {
	current := "not set (open network)"
	if e.draft.WiFiPassword != "" {
		current = config.MaskedPassword
	}
	items := []menuItem{
		{key: "1", label: "change password"},
		{key: "2", label: "clear password (open network)"},
	}
	notes := []string{"Password input uses systemd-ask-password (masked)."}
	return e.runMenu("WiFi password", current, notes, items, func(choice string) (string, bool, error) {
		switch choice {
		case "1":
			result, err := e.pw(WiFiPasswordPromptMessage)
			if err != nil {
				return "password prompt failed: " + err.Error(), false, nil
			}
			// Enter at the helper returns an empty value: keep the old password.
			if result != "" {
				e.draft.WiFiPassword = result
			}
			return "", true, nil
		case "2":
			e.draft.WiFiPassword = ""
			return "", true, nil
		default:
			return "choose 1, 2, or Enter to keep current", false, nil
		}
	})
}

func (e *editor) editDNS() error {
	items := []menuItem{
		{key: "1", label: "defaults (Cloudflare/Quad9/Google)"},
		{key: "2", label: "DHCP (no DNS pinning)"},
		{key: "3", label: "custom IP list"},
	}
	notes := []string{"Default pins public resolvers for every network."}
	return e.runMenu("DNS servers", displayDNS(e.draft.DnsServers), notes, items, func(choice string) (string, bool, error) {
		switch choice {
		case "1":
			e.draft.DnsServers = append([]string{}, config.DNSServersDefault...)
			return "", true, nil
		case "2":
			e.draft.DnsServers = []string{}
			return "", true, nil
		case "3":
			value, canceled, err := e.promptValidated(
				"DNS servers",
				displayDNS(e.draft.DnsServers),
				[]string{"Enter comma- or space-separated IP addresses."},
				"Enter cancels.",
				func(v string) (string, error) {
					if _, parseErr := config.ParseDNSServers(v); parseErr != nil {
						return "", parseErr
					}
					return v, nil
				},
			)
			if err != nil {
				return "", false, err
			}
			if canceled {
				return "", true, nil
			}
			servers, parseErr := config.ParseDNSServers(value)
			if parseErr != nil {
				return parseErr.Error(), false, nil
			}
			e.draft.DnsServers = servers
			return "", true, nil
		default:
			return "choose 1, 2, or 3, or Enter to keep current", false, nil
		}
	})
}

func (e *editor) editGovernor() error {
	options := governorOptions()
	items := make([]menuItem, 0, len(options))
	for i, governor := range options {
		items = append(items, menuItem{key: strconv.Itoa(i + 1), label: governor})
	}
	current := e.draft.CpuGovernor
	if current == "" {
		current = "not set"
	}
	return e.runMenu("CPU governor", current, nil, items, func(choice string) (string, bool, error) {
		idx, err := strconv.Atoi(choice)
		if err != nil || idx < 1 || idx > len(options) {
			return fmt.Sprintf("choose a governor number 1-%d, or Enter to keep current", len(options)), false, nil
		}
		e.draft.CpuGovernor = options[idx-1]
		return "", true, nil
	})
}

func (e *editor) editVoice() error {
	models := []string{"tiny", "base", "small", "medium"}
	items := []menuItem{{key: "0", label: "disabled"}}
	for i, model := range models {
		items = append(items, menuItem{key: strconv.Itoa(i + 1), label: model})
	}
	current := e.draft.VoiceToText
	if current == "" {
		current = "disabled"
	}
	return e.runMenu("Voice dictation", current, nil, items, func(choice string) (string, bool, error) {
		if choice == "0" {
			e.draft.VoiceToText = ""
			return "", true, nil
		}
		idx, err := strconv.Atoi(choice)
		if err != nil || idx < 1 || idx > len(models) {
			return fmt.Sprintf("choose 0 or a model number 1-%d, or Enter to keep current", len(models)), false, nil
		}
		e.draft.VoiceToText = models[idx-1]
		return "", true, nil
	})
}

func menuHeader(title string) uiLine {
	return uiLine{spans: []span{
		{text: "  zerno / configuration"},
		{text: " > ", style: sgrMuted},
		{text: title},
	}}
}

func noteLine(note string) uiLine {
	lower := strings.ToLower(note)
	switch {
	case strings.HasPrefix(lower, "error:"):
		return styledLine(sgrRed, "  "+note)
	case strings.HasPrefix(lower, "warning"):
		return styledLine(sgrYellow, "  "+note)
	default:
		return styledLine(sgrMuted, "  "+note)
	}
}

func (e *editor) runMenu(title, current string, notes []string, items []menuItem, handle func(string) (string, bool, error)) error {
	scrollTop := 0
	errText := ""
	for {
		body := []uiLine{{
			spans: []span{
				{text: "  Current: ", style: sgrMuted},
				{text: current},
			},
		}}
		for _, note := range notes {
			body = append(body, noteLine(note))
		}
		for _, item := range items {
			body = append(body, uiLine{spans: []span{
				{text: fmt.Sprintf("  %-3s  ", item.key), style: sgrMuted},
				{text: item.label},
			}})
		}

		capacity := bodyCapacity(e.term.height)
		maxStart := 0
		if len(body) > capacity {
			maxStart = len(body) - capacity
		}
		if scrollTop > maxStart {
			scrollTop = maxStart
		}
		if scrollTop < 0 {
			scrollTop = 0
		}

		status := textLine("")
		if errText != "" {
			status = uiLine{spans: []span{
				{text: "  error: ", style: sgrRed},
				{text: flattenError(errors.New(errText)), style: sgrRed},
			}}
		} else if maxStart > 0 {
			end := scrollTop + capacity
			if end > len(body) {
				end = len(body)
			}
			status = styledLine(sgrMuted, fmt.Sprintf("  rows %d-%d of %d", scrollTop+1, end, len(body)))
		}

		actions := "  Enter keeps current"
		if maxStart > 0 {
			actions = "  [p] prev  [n] next   Enter keeps current"
		}
		clamped, _, _ := renderScreen(e.out, e.term, menuHeader(title), body, scrollTop, status, actions, "  > ")
		scrollTop = clamped

		line, err := e.in.ReadLine()
		if err != nil {
			return err
		}
		choice := strings.ToLower(strings.TrimSpace(line))
		if choice == "" {
			return nil
		}
		if maxStart > 0 {
			switch choice {
			case "p":
				scrollTop -= capacity
				if scrollTop < 0 {
					scrollTop = 0
				}
				errText = ""
				continue
			case "n":
				scrollTop += capacity
				if scrollTop > maxStart {
					scrollTop = maxStart
				}
				errText = ""
				continue
			}
		}
		msg, done, handleErr := handle(choice)
		if handleErr != nil {
			return handleErr
		}
		if msg != "" {
			errText = msg
			continue
		}
		if done {
			return nil
		}
		errText = fmt.Sprintf("invalid choice %q", choice)
	}
}

func (e *editor) renderInputScreen(title, current string, body []string, errText, hint string, scrollTop int) (int, int, int) {
	var lines []uiLine
	if current != "" {
		lines = append(lines, uiLine{spans: []span{
			{text: "  Current: ", style: sgrMuted},
			{text: current},
		}})
	}
	for _, line := range body {
		lines = append(lines, textLine("  "+line))
	}
	status := textLine("")
	if errText != "" {
		status = uiLine{spans: []span{
			{text: "  error: ", style: sgrRed},
			{text: flattenError(errors.New(errText)), style: sgrRed},
		}}
	}
	actions := ""
	if hint != "" {
		actions = "  " + hint
	}
	return renderScreen(e.out, e.term, menuHeader(title), lines, scrollTop, status, actions, "  > ")
}

func (e *editor) promptValidated(title, current string, body []string, hint string, validate func(string) (string, error)) (string, bool, error) {
	scrollTop := 0
	errText := ""
	for {
		clamped, _, _ := e.renderInputScreen(title, current, body, errText, hint, scrollTop)
		scrollTop = clamped
		line, err := e.in.ReadLine()
		if err != nil {
			return "", false, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return "", true, nil
		}
		value, validateErr := validate(trimmed)
		if validateErr != nil {
			errText = validateErr.Error()
			continue
		}
		return value, false, nil
	}
}
