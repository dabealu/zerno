package config

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// DiskInfo describes one physical disk offered by the config editor.
type DiskInfo struct {
	Name  string
	Size  string
	Model string
}

// ListDisks returns physical disks only (lsblk TYPE=disk): loop/ram/zram
// devices are not valid install targets.
func ListDisks() ([]DiskInfo, error) {
	out, err := exec.Command(
		"lsblk", "--json", "--output=NAME,SIZE,MODEL,TYPE", "--nodeps",
	).Output()
	if err != nil {
		return nil, fmt.Errorf("list block devices: %w", err)
	}

	var parsed struct {
		Blockdevices []struct {
			Name  string `json:"name"`
			Size  string `json:"size"`
			Model string `json:"model"`
			Type  string `json:"type"`
		} `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parse block devices: %w", err)
	}

	disks := make([]DiskInfo, 0, len(parsed.Blockdevices))
	for _, dev := range parsed.Blockdevices {
		if dev.Type != "disk" {
			continue
		}
		disks = append(disks, DiskInfo{
			Name:  strings.TrimSpace(dev.Name),
			Size:  strings.TrimSpace(dev.Size),
			Model: strings.TrimSpace(dev.Model),
		})
	}
	return disks, nil
}

// PartitionPrefix returns the separator between device name and partition
// number: nvme0n1p2 / mmcblk0p2-style devices need "p", classic sda2 needs "".
func PartitionPrefix(dev string) string {
	return partNumPrefix(dev)
}

// partNumPrefix returns the separator between device name and partition
// number: nvme0n1p2 / mmcblk0p2-style devices need "p", classic sda2 needs "".
func partNumPrefix(dev string) string {
	if strings.HasPrefix(dev, "nvme") || strings.HasPrefix(dev, "mmcblk") {
		return "p"
	}
	return ""
}

var netInterfaceRegex = regexp.MustCompile(`^(wlan|wlp|eth|enp).*`)

// ListNetworkInterfaces returns interfaces matching zerno's historical naming
// rules. The slice is ordered as /sys/class/net is (alphabetical).
func ListNetworkInterfaces() ([]string, error) {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	var devices []string
	for _, entry := range entries {
		if netInterfaceRegex.MatchString(entry.Name()) {
			devices = append(devices, entry.Name())
		}
	}
	return devices, nil
}

// IsWirelessInterface preserves the historical WiFi naming rule used to
// derive WiFiEnabled when selecting an interface.
func IsWirelessInterface(isoDev string) bool {
	return strings.HasPrefix(isoDev, "wlan") || strings.HasPrefix(isoDev, "wlp")
}

// ResolvePersistentNetDev resolves the predictable interface name that will
// exist after reboot for an ArchISO interface name.
func ResolvePersistentNetDev(isoDev string) (string, error) {
	out, err := exec.Command(
		"udevadm", "test-builtin", "net_id", filepath.Join("/sys/class/net", isoDev),
	).Output()
	if err != nil {
		return "", fmt.Errorf("resolve persistent interface name for %s: %w", isoDev, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ID_NET_NAME_PATH=") {
			name := strings.TrimPrefix(line, "ID_NET_NAME_PATH=")
			if name != "" {
				return name, nil
			}
		}
	}
	return "", fmt.Errorf(
		"failed to resolve persistent interface name for %s (udevadm net_id returned nothing) - networking would be broken after install",
		isoDev,
	)
}

// availableGovernors lists the CPU governors the running kernel exposes for
// CPU0, with 'powersave' placed first when offered. Unable to read the sysfs
// list -> empty, caller falls back to the common two.
func availableGovernors() []string {
	data, err := os.ReadFile("/sys/devices/system/cpu/cpu0/cpufreq/scaling_available_governors")
	if err != nil {
		return nil
	}
	options := strings.Fields(string(data))
	if len(options) == 0 {
		return nil
	}
	ordered := make([]string, 0, len(options))
	for _, g := range options {
		if g == "powersave" {
			ordered = append(ordered, g)
		}
	}
	for _, g := range options {
		if g != "powersave" {
			ordered = append(ordered, g)
		}
	}
	return ordered
}

// GovernorOptions returns governors selectable in the editor, with the
// historical powersave/performance fallback.
func GovernorOptions() []string {
	options := availableGovernors()
	if len(options) == 0 {
		return []string{"powersave", "performance"}
	}
	return options
}

// LookupUserIDs resolves an existing local account's numeric UID/GID.
func LookupUserIDs(username string) (uid, gid int, ok bool) {
	if username == "" {
		return 0, 0, false
	}
	u, err := user.Lookup(username)
	if err != nil {
		return 0, 0, false
	}
	uid, err = strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, false
	}
	gid, err = strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, false
	}
	return uid, gid, true
}

var archISOPath = "/run/archiso"

// IsArchISO reports whether zerno is running from the disposable ArchISO live
// environment.
func IsArchISO() bool {
	_, err := os.Stat(archISOPath)
	return err == nil
}

var uefiPath = "/sys/firmware/efi"

// CheckUEFI reports whether the system booted in UEFI mode (required by systemd-boot).
func CheckUEFI() error {
	if _, err := os.Stat(uefiPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("systemd-boot requires UEFI — /sys/firmware/efi not found")
		}
		return fmt.Errorf("check UEFI: %w", err)
	}
	return nil
}
