package config

import (
	"encoding/json"
)

// MaskedPassword is the fixed placeholder rendered for any nonempty WiFi
// password in previews and --show output.
const MaskedPassword = "********"

// DNSServersDefault is the resolver list for a fresh parameters.json
// (Cloudflare/Quad9/Google, dual-stack). [] in parameters.json opts out of
// pinning (per-link DHCP DNS wins); an absent key loads as [] too, so the
// default only applies at generation time, never at load.
var DNSServersDefault = []string{
	"1.1.1.1",
	"9.9.9.10",
	"8.8.8.8",
	"2606:4700:4700::1111",
	"2620:fe::10",
	"2001:4860:4860::8888",
}

type Config struct {
	BlockDevice   string
	PartNum       int
	PartNumPrefix string
	Timezone      string
	Hostname      string
	Username      string
	UserID        int
	UserGID       int
	NetDev        string
	NetDevISO     string
	WiFiEnabled   bool
	WiFiSSID      string
	WiFiPassword  string
	SecureBoot    bool
	CpuGovernor   string
	VoiceToText   string
	Steam         bool
	Qemu          bool
	DnsServers    []string
	// SwapSizePercent is the swapfile size as a percentage of RAM. zerno's
	// swap exists solely for hibernation; 0 disables swap (and hibernation).
	SwapSizePercent int
}

// String renders the configuration as JSON with any nonempty WiFi password
// replaced by MaskedPassword. The actual Config is not modified.
func (c *Config) String() string {
	if c == nil {
		return "null"
	}
	preview := *c
	if preview.WiFiPassword != "" {
		preview.WiFiPassword = MaskedPassword
	}
	data, _ := json.MarshalIndent(&preview, "", "  ")
	return string(data)
}

// Clone returns a deep copy safe for editing as a draft. Nil and explicit
// empty DnsServers are preserved distinctly.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	clone := *c
	if c.DnsServers != nil {
		clone.DnsServers = append(make([]string, 0, len(c.DnsServers)), c.DnsServers...)
	} else {
		clone.DnsServers = nil
	}
	return &clone
}
