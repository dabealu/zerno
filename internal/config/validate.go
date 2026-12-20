package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
)

var (
	nameRe        = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	blockDeviceRe = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
	timezoneRe    = regexp.MustCompile(`^[a-zA-Z0-9]+(?:[/_+-][a-zA-Z0-9]+)*$`)
	cpuGovernorRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	voiceModels   = []string{"tiny", "base", "small", "medium"}
)

// ValidationError collects all configuration problems found in one pass.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return strings.Join(e.Problems, "; ")
}

type problemList []string

func (p *problemList) add(err error) {
	if err == nil {
		return
	}
	var ve *ValidationError
	if errors.As(err, &ve) {
		*p = append(*p, ve.Problems...)
		return
	}
	*p = append(*p, err.Error())
}

func (p problemList) err() error {
	if len(p) == 0 {
		return nil
	}
	return &ValidationError{Problems: p}
}

// ValidateHostname checks the hostname syntax.
func ValidateHostname(v string) error {
	if v == "" {
		return errors.New("hostname is required")
	}
	if !nameRe.MatchString(v) {
		return fmt.Errorf("invalid hostname %q: allowed: letters, digits, '.', '-', '_'", v)
	}
	return nil
}

// ValidateUsername checks the username syntax.
func ValidateUsername(v string) error {
	if v == "" {
		return errors.New("username is required")
	}
	if !nameRe.MatchString(v) {
		return fmt.Errorf("invalid username %q: allowed: letters, digits, '.', '-', '_'", v)
	}
	return nil
}

// ValidateTimezone checks the timezone path syntax.
func ValidateTimezone(v string) error {
	if v == "" {
		return errors.New("timezone is required")
	}
	if !timezoneRe.MatchString(v) {
		return fmt.Errorf("invalid timezone %q: allowed: letters, digits, '/', '_', '+', '-'", v)
	}
	return nil
}

// ValidateBlockDevice checks the disk name syntax (without /dev/).
func ValidateBlockDevice(v string) error {
	if !blockDeviceRe.MatchString(v) {
		return fmt.Errorf("invalid block device %q: allowed: letters and digits", v)
	}
	return nil
}

// ValidateDisk checks the target disk fields. An empty device means diskless
// (valid for sync) and skips the remaining checks.
func ValidateDisk(dev string, partNum int, prefix string) error {
	if dev == "" {
		return nil
	}
	var p problemList
	p.add(ValidateBlockDevice(dev))
	if partNum <= 0 {
		p.add(fmt.Errorf("invalid partition number: %d", partNum))
	}
	if want := PartitionPrefix(dev); prefix != want {
		p.add(fmt.Errorf("invalid partition prefix %q for block device %q (expected %q)", prefix, dev, want))
	}
	return p.err()
}

// ValidateCPUGovernor checks that a CPU governor is set and syntactically
// valid. Whether the kernel currently offers it is checked by the editor and
// handled with a safe fallback when applying settings.
func ValidateCPUGovernor(v string) error {
	if v == "" {
		return errors.New("cpu governor is required")
	}
	if !cpuGovernorRe.MatchString(v) {
		return fmt.Errorf("invalid cpu governor %q: allowed: letters, digits, '_', '-'", v)
	}
	return nil
}

// ValidateCPUGovernorChoice checks syntax plus membership in the live options
// offered by the machine.
func ValidateCPUGovernorChoice(v string, options []string) error {
	if err := ValidateCPUGovernor(v); err != nil {
		return err
	}
	if !slices.Contains(options, v) {
		return fmt.Errorf("invalid cpu governor %q: choose one of %v", v, options)
	}
	return nil
}

// ValidateVoiceToText checks the dictation model choice.
func ValidateVoiceToText(v string) error {
	if v == "" || slices.Contains(voiceModels, v) {
		return nil
	}
	return fmt.Errorf("invalid voice dictation model %q: choose one of %v or disabled", v, voiceModels)
}

// ValidateSwapPercent checks a swap percentage (0 disables swap).
func ValidateSwapPercent(v int) error {
	if v < 0 || v > 100 {
		return fmt.Errorf("invalid swap size %d%%: must be between 0 and 100", v)
	}
	return nil
}

// ValidateDNSIP checks one DNS server address.
func ValidateDNSIP(v string) error {
	addr, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil || addr.Zone() != "" {
		return fmt.Errorf("invalid DNS server %q", v)
	}
	return nil
}

// ValidateDNSServers checks every configured DNS server address.
func ValidateDNSServers(servers []string) error {
	var p problemList
	for _, server := range servers {
		p.add(ValidateDNSIP(server))
	}
	return p.err()
}

// ValidateWiFiSSID checks that an SSID is nonempty.
func ValidateWiFiSSID(v string) error {
	if strings.TrimSpace(v) == "" {
		return errors.New("wifi SSID is required")
	}
	return nil
}

// ParseDNSServers parses a comma/space separated IP list entered in the
// editor.
func ParseDNSServers(input string) ([]string, error) {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) == 0 {
		return nil, errors.New("enter at least one DNS server address")
	}
	servers := make([]string, 0, len(fields))
	for _, field := range fields {
		if err := ValidateDNSIP(field); err != nil {
			return nil, err
		}
		addr, _ := netip.ParseAddr(field)
		servers = append(servers, addr.String())
	}
	return servers, nil
}

// Validate applies common configuration checks. A diskless configuration is
// valid (for sync); bootstrap and sync add their own environment checks in
// ValidateBootstrap / ValidateSync.
func (c *Config) Validate() error {
	var p problemList
	p.add(ValidateHostname(c.Hostname))
	p.add(ValidateTimezone(c.Timezone))
	p.add(ValidateUsername(c.Username))
	p.add(ValidateDisk(c.BlockDevice, c.PartNum, c.PartNumPrefix))
	if c.NetDev == "" {
		p.add(errors.New("network device is required"))
	}
	if c.WiFiEnabled {
		p.add(ValidateWiFiSSID(c.WiFiSSID))
	}
	p.add(ValidateCPUGovernor(c.CpuGovernor))
	p.add(ValidateVoiceToText(c.VoiceToText))
	p.add(ValidateSwapPercent(c.SwapSizePercent))
	p.add(ValidateDNSServers(c.DnsServers))
	return p.err()
}

// ValidateBootstrap runs common validation plus the live ArchISO requirements:
// root, UEFI, and an existing physical target disk matching the partition
// fields.
func (c *Config) ValidateBootstrap() error {
	return c.validateBootstrap(os.Geteuid(), CheckUEFI, ListDisks)
}

func (c *Config) validateBootstrap(euid int, checkUEFI func() error, listDisks func() ([]DiskInfo, error)) error {
	var p problemList
	p.add(c.Validate())
	if euid != 0 {
		p.add(errors.New("bootstrap requires root privileges"))
	}
	p.add(checkUEFI())
	switch {
	case c.BlockDevice == "":
		p.add(errors.New("target disk is required for bootstrap"))
	case c.PartNum != 2:
		p.add(fmt.Errorf("target partition number must be 2 for bootstrap (got %d)", c.PartNum))
	case c.PartNumPrefix != PartitionPrefix(c.BlockDevice):
		// Already reported by common validation.
	default:
		disks, err := listDisks()
		if err != nil {
			p.add(fmt.Errorf("cannot inspect target disk %s: %v", c.BlockDevice, err))
		} else if !slices.ContainsFunc(disks, func(d DiskInfo) bool { return d.Name == c.BlockDevice }) {
			p.add(fmt.Errorf("target disk /dev/%s does not exist or is not a physical disk", c.BlockDevice))
		}
	}
	return p.err()
}

// ValidateSync runs common validation plus the installed-system requirements:
// root and an existing configured user with matching UID/GID.
func (c *Config) ValidateSync() error {
	return c.validateSync(os.Geteuid(), LookupUserIDs)
}

func (c *Config) validateSync(euid int, lookupUserIDs func(string) (int, int, bool)) error {
	var p problemList
	p.add(c.Validate())
	if euid != 0 {
		p.add(errors.New("sync requires root privileges"))
	}
	if c.Username != "" {
		uid, gid, ok := lookupUserIDs(c.Username)
		if !ok {
			p.add(fmt.Errorf("configured user %q does not exist on this system", c.Username))
		} else if uid != c.UserID || gid != c.UserGID {
			p.add(fmt.Errorf(
				"configured user %q has UID:GID %d:%d on this system but configuration has %d:%d",
				c.Username, uid, gid, c.UserID, c.UserGID,
			))
		}
	}
	return p.err()
}
