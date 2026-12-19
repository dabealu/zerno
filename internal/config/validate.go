package config

import (
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
)

var (
	hostnameRe    = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	usernameRe    = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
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

func problemsError(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return &ValidationError{Problems: problems}
}

// ValidateHostname checks the hostname syntax.
func ValidateHostname(v string) error {
	if v == "" {
		return fmt.Errorf("hostname is required")
	}
	if !hostnameRe.MatchString(v) {
		return fmt.Errorf("invalid hostname %q: allowed: letters, digits, '.', '-', '_'", v)
	}
	return nil
}

// ValidateUsername checks the username syntax.
func ValidateUsername(v string) error {
	if v == "" {
		return fmt.Errorf("username is required")
	}
	if !usernameRe.MatchString(v) {
		return fmt.Errorf("invalid username %q: allowed: letters, digits, '.', '-', '_'", v)
	}
	return nil
}

// ValidateTimezone checks the timezone path syntax.
func ValidateTimezone(v string) error {
	if v == "" {
		return fmt.Errorf("timezone is required")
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

// governorOptions is a test seam for the available CPU governor list.
var governorOptions = GovernorOptions

// ValidateCPUGovernor checks that a CPU governor is set and is one of the
// options offered by the running kernel.
func ValidateCPUGovernor(v string) error {
	if v == "" {
		return fmt.Errorf("cpu governor is required")
	}
	if !cpuGovernorRe.MatchString(v) {
		return fmt.Errorf("invalid cpu governor %q: allowed: letters, digits, '_', '-'", v)
	}
	options := governorOptions()
	if !slices.Contains(options, v) {
		return fmt.Errorf("invalid cpu governor %q: choose one of %v", v, options)
	}
	return nil
}

// ValidateVoiceToText checks the dictation model choice.
func ValidateVoiceToText(v string) error {
	if v == "" {
		return nil
	}
	for _, model := range voiceModels {
		if v == model {
			return nil
		}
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

// ParseDNSServers parses a comma/space separated IP list entered in the
// editor.
func ParseDNSServers(input string) ([]string, error) {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("enter at least one DNS server address")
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
	var problems []string
	add := func(err error) {
		if err == nil {
			return
		}
		if ve, ok := err.(*ValidationError); ok {
			problems = append(problems, ve.Problems...)
			return
		}
		problems = append(problems, err.Error())
	}

	add(ValidateHostname(c.Hostname))
	add(ValidateTimezone(c.Timezone))
	add(ValidateUsername(c.Username))

	if c.BlockDevice != "" {
		add(ValidateBlockDevice(c.BlockDevice))
		if c.PartNum <= 0 {
			problems = append(problems, fmt.Sprintf("invalid partition number: %d", c.PartNum))
		}
		wantPrefix := partNumPrefix(c.BlockDevice)
		if c.PartNumPrefix != wantPrefix {
			problems = append(problems, fmt.Sprintf(
				"invalid partition prefix %q for block device %q (expected %q)",
				c.PartNumPrefix, c.BlockDevice, wantPrefix,
			))
		}
	}

	if c.NetDev == "" {
		problems = append(problems, "network device is required")
	}
	if c.WiFiEnabled && strings.TrimSpace(c.WiFiSSID) == "" {
		problems = append(problems, "wifi SSID is required when wifi is enabled")
	}

	add(ValidateCPUGovernor(c.CpuGovernor))
	add(ValidateVoiceToText(c.VoiceToText))

	add(ValidateSwapPercent(c.SwapSizePercent))
	for _, dns := range c.DnsServers {
		add(ValidateDNSIP(dns))
	}
	return problemsError(problems)
}

// ValidateStrict is kept as an alias for Validate for older callers.
func (c *Config) ValidateStrict() error {
	return c.Validate()
}

// Test seams for environment-dependent preflight checks.
var (
	geteuid          = os.Geteuid
	detectDisks      = ListDisks
	lookupAccountIDs = LookupUserIDs
	checkUEFI        = CheckUEFI
)

// ValidateBootstrap runs common validation plus the live ArchISO requirements:
// root, UEFI, and an existing physical target disk matching the partition
// fields.
func (c *Config) ValidateBootstrap() error {
	var problems []string
	if err := c.Validate(); err != nil {
		if ve, ok := err.(*ValidationError); ok {
			problems = append(problems, ve.Problems...)
		} else {
			problems = append(problems, err.Error())
		}
	}
	if geteuid() != 0 {
		problems = append(problems, "bootstrap requires root privileges")
	}
	if err := checkUEFI(); err != nil {
		problems = append(problems, err.Error())
	}

	switch {
	case c.BlockDevice == "":
		problems = append(problems, "target disk is required for bootstrap")
	case c.PartNum != 2:
		problems = append(problems, fmt.Sprintf("target partition number must be 2 for bootstrap (got %d)", c.PartNum))
	case c.PartNumPrefix != partNumPrefix(c.BlockDevice):
		// Already reported by common validation.
	default:
		disks, err := detectDisks()
		if err != nil {
			problems = append(problems, fmt.Sprintf("cannot inspect target disk %s: %v", c.BlockDevice, err))
		} else {
			found := false
			for _, disk := range disks {
				if disk.Name == c.BlockDevice {
					found = true
					break
				}
			}
			if !found {
				problems = append(problems, fmt.Sprintf(
					"target disk /dev/%s does not exist or is not a physical disk", c.BlockDevice,
				))
			}
		}
	}
	return problemsError(problems)
}

// ValidateSync runs common validation plus the installed-system requirements:
// root and an existing configured user with matching UID/GID.
func (c *Config) ValidateSync() error {
	var problems []string
	if err := c.Validate(); err != nil {
		if ve, ok := err.(*ValidationError); ok {
			problems = append(problems, ve.Problems...)
		} else {
			problems = append(problems, err.Error())
		}
	}
	if geteuid() != 0 {
		problems = append(problems, "sync requires root privileges")
	}
	if c.Username != "" {
		uid, gid, ok := lookupAccountIDs(c.Username)
		if !ok {
			problems = append(problems, fmt.Sprintf("configured user %q does not exist on this system", c.Username))
		} else if uid != c.UserID || gid != c.UserGID {
			problems = append(problems, fmt.Sprintf(
				"configured user %q has UID:GID %d:%d on this system but configuration has %d:%d",
				c.Username, uid, gid, c.UserID, c.UserGID,
			))
		}
	}
	return problemsError(problems)
}
