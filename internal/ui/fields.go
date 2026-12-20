package ui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"zerno/internal/config"
)

// Detection seams used by field prompts; overridden in tests.
var (
	lookupUserIDs           = config.LookupUserIDs
	recommendedSwapPercent  = config.RecommendedSwapPercent
	listDisks               = config.ListDisks
	listNetworkInterfaces   = config.ListNetworkInterfaces
	resolvePersistentNetDev = config.ResolvePersistentNetDev
	governorOptions         = config.GovernorOptions
)

func promptHostname(p *prompter, cfg *config.Config) error {
	value, _, err := p.askValidated("Hostname", "", cfg.Hostname, config.ValidateHostname)
	if err != nil {
		return err
	}
	cfg.Hostname = value
	return nil
}

func promptUsername(p *prompter, cfg *config.Config) error {
	value, changed, err := p.askValidated("Username", "", cfg.Username, config.ValidateUsername)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	cfg.Username = value
	// Resolve an existing local account's UID/GID instead of assuming 1000.
	if uid, gid, ok := lookupUserIDs(cfg.Username); ok {
		cfg.UserID = uid
		cfg.UserGID = gid
	}
	return nil
}

func promptTimezone(p *prompter, cfg *config.Config) error {
	value, _, err := p.askValidated("Timezone", "", cfg.Timezone, config.ValidateTimezone)
	if err != nil {
		return err
	}
	cfg.Timezone = value
	return nil
}

func promptDisk(p *prompter, cfg *config.Config) error {
	disks, detectErr := listDisks()
	switch {
	case detectErr != nil:
		fmt.Fprintf(p.out, "warning: %v\n", detectErr)
	case len(disks) == 0:
		fmt.Fprintln(p.out, "No physical disks detected.")
	}
	fmt.Fprintln(p.out, "Disks:")
	fmt.Fprintln(p.out, "  0) none (diskless sync config)")
	for i, disk := range disks {
		label := "/dev/" + disk.Name
		if disk.Size != "" {
			label += "  " + disk.Size
		}
		model := disk.Model
		if model == "" {
			model = "unknown model"
		}
		fmt.Fprintf(p.out, "  %d) %s  %s\n", i+1, label, model)
	}

	current := "not selected"
	if cfg.BlockDevice != "" {
		current = "/dev/" + cfg.BlockDevice
	}
	for {
		input, err := p.ask(p.promptLabel("Target disk", current, "number"))
		if err != nil {
			return err
		}
		if input == "" {
			if err := validateDiskState(cfg); err != nil {
				p.printError(err)
				continue
			}
			return nil
		}
		choice, convErr := strconv.Atoi(input)
		if convErr != nil || choice < 0 || choice > len(disks) {
			if len(disks) == 0 {
				p.printError(errors.New("enter 0 for none, or Enter to keep current"))
			} else {
				p.printError(fmt.Errorf("choose 0 for none or a disk number 1-%d", len(disks)))
			}
			continue
		}
		if choice == 0 {
			cfg.BlockDevice = ""
			cfg.PartNum = 0
			cfg.PartNumPrefix = ""
			return nil
		}
		disk := disks[choice-1]
		cfg.BlockDevice = disk.Name
		cfg.PartNum = 2
		cfg.PartNumPrefix = config.PartitionPrefix(disk.Name)
		return nil
	}
}

func validateDiskState(cfg *config.Config) error {
	if cfg.BlockDevice == "" {
		return nil
	}
	if err := config.ValidateBlockDevice(cfg.BlockDevice); err != nil {
		return err
	}
	if cfg.PartNum <= 0 {
		return fmt.Errorf("invalid partition number: %d", cfg.PartNum)
	}
	want := config.PartitionPrefix(cfg.BlockDevice)
	if cfg.PartNumPrefix != want {
		return fmt.Errorf("invalid partition prefix %q for block device %q (expected %q)",
			cfg.PartNumPrefix, cfg.BlockDevice, want)
	}
	return nil
}

func promptSwap(p *prompter, cfg *config.Config) error {
	hint := "0-100, 0 disables"
	if recommended, err := recommendedSwapPercent(); err == nil {
		hint = fmt.Sprintf("0-100, 0 disables; recommended %d", recommended)
	}
	current := strconv.Itoa(cfg.SwapSizePercent)
	for {
		input, err := p.ask(p.promptLabel("Swap size % of RAM", current, hint))
		if err != nil {
			return err
		}
		if input == "" {
			if err := config.ValidateSwapPercent(cfg.SwapSizePercent); err != nil {
				p.printError(err)
				continue
			}
			return nil
		}
		raw := strings.TrimSpace(strings.TrimSuffix(input, "%"))
		pct, convErr := strconv.Atoi(raw)
		if convErr != nil {
			p.printError(fmt.Errorf("invalid swap size %q: enter an integer from 0 to 100", input))
			continue
		}
		if err := config.ValidateSwapPercent(pct); err != nil {
			p.printError(err)
			continue
		}
		cfg.SwapSizePercent = pct
		return nil
	}
}

func promptSecureBoot(p *prompter, cfg *config.Config) error {
	value, err := p.askBool("Secure Boot", cfg.SecureBoot)
	if err != nil {
		return err
	}
	cfg.SecureBoot = value
	return nil
}

func promptInterface(p *prompter, cfg *config.Config) error {
	interfaces, detectErr := listNetworkInterfaces()
	switch {
	case detectErr != nil:
		fmt.Fprintf(p.out, "warning: %v\n", detectErr)
	case len(interfaces) == 0:
		fmt.Fprintln(p.out, "No network interfaces detected.")
	default:
		fmt.Fprintln(p.out, "Interfaces:")
	}
	for i, name := range interfaces {
		kind := "Ethernet"
		if config.IsWirelessInterface(name) {
			kind = "WiFi"
		}
		fmt.Fprintf(p.out, "  %d) %s (%s)\n", i+1, name, kind)
	}

	current := interfaceDisplay(cfg)
	for {
		input, err := p.ask(p.promptLabel("Interface", current, "number"))
		if err != nil {
			return err
		}
		if input == "" {
			if cfg.NetDev == "" {
				p.printError(errors.New("network device is required"))
				continue
			}
			return nil
		}
		choice, convErr := strconv.Atoi(input)
		if convErr != nil || choice < 1 || choice > len(interfaces) {
			if len(interfaces) == 0 {
				p.printError(errors.New("no network interfaces available; press Enter to keep current"))
			} else {
				p.printError(fmt.Errorf("choose an interface number 1-%d", len(interfaces)))
			}
			continue
		}
		selected := interfaces[choice-1]
		persistent, resolveErr := resolvePersistentNetDev(selected)
		if resolveErr != nil {
			p.printError(resolveErr)
			continue
		}
		cfg.NetDevISO = selected
		cfg.NetDev = persistent
		cfg.WiFiEnabled = config.IsWirelessInterface(selected)
		return nil
	}
}

func interfaceDisplay(cfg *config.Config) string {
	if cfg.NetDevISO == "" && cfg.NetDev == "" {
		return "not selected"
	}
	kind := "Ethernet"
	if config.IsWirelessInterface(cfg.NetDevISO) || (cfg.NetDevISO == "" && cfg.WiFiEnabled) {
		kind = "WiFi"
	}
	switch {
	case cfg.NetDevISO == "":
		return fmt.Sprintf("%s (%s)", cfg.NetDev, kind)
	case cfg.NetDev == "":
		return fmt.Sprintf("%s (%s)", cfg.NetDevISO, kind)
	default:
		return fmt.Sprintf("%s -> %s (%s)", cfg.NetDevISO, cfg.NetDev, kind)
	}
}

func validateSSID(v string) error {
	if strings.TrimSpace(v) == "" {
		return errors.New("wifi SSID is required")
	}
	return nil
}

func promptWiFi(p *prompter, cfg *config.Config) error {
	if !cfg.WiFiEnabled {
		return nil
	}
	ssid, _, err := p.askValidated("WiFi SSID", "required", cfg.WiFiSSID, validateSSID)
	if err != nil {
		return err
	}
	cfg.WiFiSSID = ssid
	return promptPassword(p, cfg)
}

func promptPassword(p *prompter, cfg *config.Config) error {
	current := "not set (open network)"
	if cfg.WiFiPassword != "" {
		current = config.MaskedPassword
	}
	prompt := p.promptLabel("WiFi password", current, "")
	result, err := p.pw(prompt)
	if err != nil {
		p.printError(fmt.Errorf("password prompt failed: %w", err))
		return nil
	}
	// Enter at the helper returns an empty value: keep the current password.
	if result != "" {
		cfg.WiFiPassword = result
	}
	return nil
}

func displayDNS(servers []string) string {
	if len(servers) == 0 {
		return "DHCP (no DNS pinning)"
	}
	if slices.Equal(servers, config.DNSServersDefault) {
		return "default"
	}
	return strings.Join(servers, ", ")
}

func validateDNSList(servers []string) error {
	for _, server := range servers {
		if err := config.ValidateDNSIP(server); err != nil {
			return err
		}
	}
	return nil
}

func promptDNS(p *prompter, cfg *config.Config) error {
	current := displayDNS(cfg.DnsServers)
	for {
		input, err := p.ask(p.promptLabel("DNS servers", current, "d=default, h=DHCP, or IP list"))
		if err != nil {
			return err
		}
		switch strings.ToLower(input) {
		case "":
			if err := validateDNSList(cfg.DnsServers); err != nil {
				p.printError(err)
				continue
			}
			return nil
		case "d", "default", "defaults":
			cfg.DnsServers = append([]string{}, config.DNSServersDefault...)
			return nil
		case "h", "dhcp":
			cfg.DnsServers = []string{}
			return nil
		default:
			servers, parseErr := config.ParseDNSServers(input)
			if parseErr != nil {
				p.printError(parseErr)
				continue
			}
			cfg.DnsServers = servers
			return nil
		}
	}
}

func promptGovernor(p *prompter, cfg *config.Config) error {
	options := governorOptions()
	hint := fmt.Sprintf("options: %s", strings.Join(options, ", "))
	value, _, err := p.askValidated("CPU governor", hint, cfg.CpuGovernor, config.ValidateCPUGovernor)
	if err != nil {
		return err
	}
	cfg.CpuGovernor = value
	return nil
}

func promptVoice(p *prompter, cfg *config.Config) error {
	current := cfg.VoiceToText
	if current == "" {
		current = "disabled"
	}
	for {
		input, err := p.ask(p.promptLabel("Voice dictation", current, "0=disabled, tiny/base/small/medium"))
		if err != nil {
			return err
		}
		if input == "" {
			if err := config.ValidateVoiceToText(cfg.VoiceToText); err != nil {
				p.printError(err)
				continue
			}
			return nil
		}
		value := strings.ToLower(input)
		if value == "0" || value == "disabled" {
			cfg.VoiceToText = ""
			return nil
		}
		if err := config.ValidateVoiceToText(value); err != nil {
			p.printError(err)
			continue
		}
		cfg.VoiceToText = value
		return nil
	}
}

func promptSteam(p *prompter, cfg *config.Config) error {
	value, err := p.askBool("Steam", cfg.Steam)
	if err != nil {
		return err
	}
	cfg.Steam = value
	return nil
}

func promptQemu(p *prompter, cfg *config.Config) error {
	value, err := p.askBool("QEMU/KVM", cfg.Qemu)
	if err != nil {
		return err
	}
	cfg.Qemu = value
	return nil
}
