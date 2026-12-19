package config

import (
	"slices"

	"zerno/internal/steps"
)

const (
	DefaultTimezone     = "Asia/Singapore"
	DefaultHostname     = "dhost"
	DefaultUsername     = "user"
	DefaultUserID       = 1000
	DefaultUserGID      = 1000
	DefaultCPUGovernor  = "powersave"
	defaultSwapPercentI = 60
)

// DefaultSwapPercent is the recommended swap size as a percentage of RAM for a
// machine with the given MemTotal (KiB). Hibernation only has to save anonymous
// memory - systemd-logind gates on Active(anon), not total RAM - so a fraction
// of RAM is normally enough. Machines up to 16 GiB get a RAM-sized swap (cheap,
// and covers the worst case); larger machines get 60%.
func DefaultSwapPercent(memTotalKB int64) int {
	const thresholdKB = 16 * 1024 * 1024 // 16 GiB
	if memTotalKB <= thresholdKB {
		return 100
	}
	return defaultSwapPercentI
}

// RecommendedSwapPercent returns the current machine's recommended swap
// percentage.
func RecommendedSwapPercent() (int, error) {
	memTotalKB, err := steps.MemTotalKB()
	if err != nil {
		return 0, err
	}
	return DefaultSwapPercent(memTotalKB), nil
}

// NewDraft returns a fresh configuration using the historical defaults.
// Detection only supplies a default when it succeeds; on failure the stable
// fallback values are kept.
func NewDraft() *Config {
	swapPercent := defaultSwapPercentI
	if pct, err := RecommendedSwapPercent(); err == nil {
		swapPercent = pct
	}
	cfg := &Config{
		Timezone:        DefaultTimezone,
		Hostname:        DefaultHostname,
		Username:        DefaultUsername,
		UserID:          DefaultUserID,
		UserGID:         DefaultUserGID,
		CpuGovernor:     DefaultCPUGovernor,
		DnsServers:      slices.Clone(DNSServersDefault),
		WiFiEnabled:     false,
		SecureBoot:      false,
		VoiceToText:     "",
		Steam:           false,
		Qemu:            false,
		SwapSizePercent: swapPercent,
	}
	if uid, gid, ok := LookupUserIDs(cfg.Username); ok {
		cfg.UserID = uid
		cfg.UserGID = gid
	}
	return cfg
}
