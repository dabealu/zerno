package install

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"zerno/assets"
	"zerno/internal/config"
	"zerno/internal/paths"
	"zerno/internal/steps"
	"zerno/internal/task"
)

// qemu configures KVM/QEMU when cfg.Qemu is set. The service handling is
// reload-safe: networkd is not restarted (that would drop the live link), the
// new .network files are picked up via `networkctl reload` instead, and
// libvirtd uses `start` (a no-op when already running) so re-runs of
// sync is idempotent.
func qemu() task.Task {
	return task.Task{
		Name: "install_qemu_kvm",
		RunFunc: func(cfg *config.Config) error {
			if !cfg.Qemu {
				return nil
			}

			if err := steps.PacmanPackages([]string{"qemu-base", "virt-manager", "dmidecode"}); err != nil {
				return err
			}
			if _, err := steps.RunCmd("usermod", "-aG", "libvirt", cfg.Username); err != nil {
				return err
			}

			for _, f := range []struct{ src, dst string }{
				{"qemu/qemu0.netdev", "/etc/systemd/network/qemu0.netdev"},
				{"qemu/qemu0.network", "/etc/systemd/network/qemu0.network"},
				{"qemu/bridge.conf", "/etc/qemu/bridge.conf"},
			} {
				if err := assets.Restore(f.src, f.dst); err != nil {
					return err
				}
			}
			if err := assets.RestoreTemplate("qemu/uplink.network", "/etc/systemd/network/qemu0-uplink.network", cfg); err != nil {
				return err
			}

			if _, err := steps.RunCmd("systemctl", "enable", "libvirtd"); err != nil {
				return err
			}
			if _, err := steps.RunCmd("systemctl", "start", "libvirtd"); err != nil {
				return err
			}
			if _, err := steps.RunCmd("networkctl", "reload"); err != nil {
				return err
			}

			fmt.Println("done, to open gui run `virt-manager`")
			return nil
		},
	}
}

func CreateISO() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("root privileges required")
	}

	relengDir := "/usr/share/archiso/configs/releng"
	repoDir := paths.RepoDir(false)
	binPath := filepath.Join(repoDir, "zerno")
	archisoDir := filepath.Join(repoDir, "archiso")
	isoBuildsDir := paths.IsoBuildsDir()
	relengCopyDir := filepath.Join(archisoDir, "releng")

	fmt.Println("building a binary")
	if _, err := steps.RunCmdIn(repoDir, "./build.sh", "--no-install"); err != nil {
		return err
	}

	if err := os.RemoveAll(archisoDir); err != nil {
		return err
	}
	if err := os.MkdirAll(archisoDir, 0755); err != nil {
		return err
	}
	if err := steps.CopyRecursive(relengDir, relengCopyDir); err != nil {
		return err
	}

	relengBinPath := filepath.Join(relengCopyDir, "airootfs/usr/local/bin/zerno")
	if err := steps.CopyFile(binPath, relengBinPath, 0755); err != nil {
		return err
	}

	profiledefPath := filepath.Join(relengCopyDir, "profiledef.sh")
	if err := steps.ReplaceLine(profiledefPath, `file_permissions=\(`, "file_permissions=(\n  [\"/usr/local/bin/zerno\"]=\"0:0:755\""); err != nil {
		return err
	}

	fmt.Println("building iso, it may take a while...")
	if _, err := steps.RunCmdIn(archisoDir, "mkarchiso",
		"-v", "-w", ".", "-o", isoBuildsDir, relengCopyDir); err != nil {
		return err
	}

	uid := 1000
	gid := 1000
	if cfg, _, exists, err := config.LoadForEdit(); err == nil && exists {
		if cfg.UserID != 0 {
			uid = cfg.UserID
		}
		if cfg.UserGID != 0 {
			gid = cfg.UserGID
		}
	}
	if err := steps.ChownRecursive(isoBuildsDir, uid, gid); err != nil {
		return err
	}
	if err := os.RemoveAll(archisoDir); err != nil {
		return err
	}

	out, _ := steps.RunCmd("lsblk")
	fmt.Println(out)
	fmt.Println("done, to create installation media run:")
	fmt.Printf("sudo cp %s/archlinux-%s-x86_64.iso /dev/sdX\n", isoBuildsDir, time.Now().Format("2006.01.02"))

	return nil
}

// TODO: organize as a task list
func FormatDevice(devPath, isoPath string) error {
	if os.Getuid() != 0 {
		return fmt.Errorf("boot-dev requires root privileges")
	}
	var devRe = regexp.MustCompile(`^/dev/[a-zA-Z0-9]+$`)
	if !devRe.MatchString(devPath) {
		return fmt.Errorf("invalid device path %q, expected /dev/<device>", devPath)
	}
	if strings.ContainsAny(isoPath, " \t\n") {
		return fmt.Errorf("iso path must not contain whitespace: %q", isoPath)
	}
	if !steps.FileExists(isoPath) {
		return fmt.Errorf("iso file not found: %s", isoPath)
	}

	isoName := filepath.Base(isoPath)
	re := regexp.MustCompile(`archlinux-(\d+\.\d+\.\d+)-x86_64\.iso`)
	matches := re.FindStringSubmatch(isoName)
	if len(matches) < 2 {
		return fmt.Errorf("unable to parse date from iso file name, expected format: archlinux-2022.10.01-x86_64.iso")
	}

	parts := strings.Split(matches[1], ".")
	if len(parts) < 2 {
		return fmt.Errorf("unable to parse date from iso file name")
	}
	isoLabel := fmt.Sprintf("ARCH_%s%s", parts[0], parts[1])

	if !steps.AskConfirmation(fmt.Sprintf("warning: this will wipe data from %s, continue?", devPath)) {
		fmt.Println("aborted")
		return nil
	}

	parted := func(args ...string) error {
		argv := append([]string{"-s", devPath}, args...)
		_, err := steps.RunCmd("parted", argv...)
		return err
	}

	// 2 GiB ISO partition: current Arch ISOs are ~1.2 GiB. Keep in sync with
	// the storage partition start below.
	const isoPartEnd = "2048MiB"

	fmt.Println("creating partitions")
	if err := parted("mklabel", "gpt"); err != nil {
		return err
	}
	if err := parted("mkpart", "Arch_ISO", "fat32", "1MiB", isoPartEnd); err != nil {
		return err
	}
	if _, err := steps.RunCmd("mkfs.fat", "-F", "32", devPath+"1"); err != nil {
		return err
	}
	if _, err := steps.RunCmd("fatlabel", devPath+"1", isoLabel); err != nil {
		return err
	}

	fmt.Printf("copying iso to %s1\n", devPath)
	mntDir := paths.IsoMountDir()
	if err := os.MkdirAll(mntDir, 0755); err != nil {
		return err
	}
	if _, err := steps.RunCmd("mount", devPath+"1", mntDir); err != nil {
		return err
	}
	if _, err := steps.RunCmd("bsdtar", "-x", "-f", isoPath, "-C", mntDir); err != nil {
		steps.RunCmd("umount", mntDir)
		os.RemoveAll(mntDir)
		return fmt.Errorf("extract iso: %w", err)
	}
	if _, err := steps.RunCmd("umount", mntDir); err != nil {
		return err
	}
	os.RemoveAll(mntDir)

	for _, argv := range [][]string{
		{"syslinux", "--directory", "syslinux", "--install", devPath + "1"},
		{"dd", "bs=440", "count=1", "conv=notrunc",
			"if=/usr/lib/syslinux/bios/gptmbr.bin", "of=" + devPath},
	} {
		if _, err := steps.RunCmd(argv[0], argv[1:]...); err != nil {
			return err
		}
	}

	if err := parted("mkpart", "FlashDrive", "ext4", isoPartEnd, "100%"); err != nil {
		return err
	}
	if _, err := steps.RunCmd("mkfs.ext4", devPath+"2"); err != nil {
		return err
	}

	fmt.Println("done")
	return nil
}

// ensureMultilib enables the multilib repository in the pacman config at path.
// It reports whether the file changed; an already-enabled repo is a no-op.
func ensureMultilib(path string) (bool, error) {
	content, err := steps.ReadFile(path)
	if err != nil {
		return false, err
	}

	lines := strings.Split(content, "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "[multilib]" {
			return false, nil
		}
	}

	commentedHeader := regexp.MustCompile(`^\s*#\s*\[multilib\]\s*$`)
	commentedSection := regexp.MustCompile(`^\s*#\s*\[`)
	commentedInclude := regexp.MustCompile(`^\s*#\s*(Include\s*=.*)$`)
	for i, line := range lines {
		if !commentedHeader.MatchString(line) {
			continue
		}
		lines[i] = "[multilib]"
		hasInclude := false
		for j := i + 1; j < len(lines); j++ {
			trimmed := strings.TrimSpace(lines[j])
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "[") || commentedSection.MatchString(lines[j]) {
				break
			}
			if strings.HasPrefix(trimmed, "Include") {
				hasInclude = true
				continue
			}
			if matches := commentedInclude.FindStringSubmatch(lines[j]); matches != nil {
				lines[j] = matches[1]
				hasInclude = true
				continue
			}
		}
		if !hasInclude {
			lines = append(lines[:i+1], append([]string{"Include = /etc/pacman.d/mirrorlist"}, lines[i+1:]...)...)
		}
		if err := steps.WriteFile(path, strings.Join(lines, "\n")); err != nil {
			return false, err
		}
		return true, nil
	}

	trimmed := strings.TrimRight(content, "\n")
	if trimmed != "" {
		trimmed += "\n\n"
	}
	trimmed += "[multilib]\nInclude = /etc/pacman.d/mirrorlist\n"
	if err := steps.WriteFile(path, trimmed); err != nil {
		return false, err
	}
	return true, nil
}

// PCI-SIG vendor IDs (static values from the PCI-SIG vendor registry).
const (
	pciVendorIntel  = "0x8086"
	pciVendorAMD    = "0x1002"
	pciVendorNVIDIA = "0x10de"
)

// detectGPUVendor walks <sysFS>/bus/pci/devices and classifies display
// controllers by class prefix 0x03 (0x030000 = VGA, 0x030200 = 3D — NVIDIA
// dGPUs in Optimus laptops enumerate as 3D, not VGA). Vendor IDs are read
// from the same sysfs entries. Discrete AMD wins over Intel iGPU; any NVIDIA
// is reported as unsupported.
func detectGPUVendor(sysFS string) (string, error) {
	devicesDir := filepath.Join(sysFS, "bus", "pci", "devices")
	entries, err := os.ReadDir(devicesDir)
	if err != nil {
		return "", fmt.Errorf("failed to list pci devices: %w", err)
	}

	amd, intel := false, false
	for _, entry := range entries {
		base := filepath.Join(devicesDir, entry.Name())
		class, err := os.ReadFile(filepath.Join(base, "class"))
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(class)), "0x03") {
			continue
		}
		vendor, err := os.ReadFile(filepath.Join(base, "vendor"))
		if err != nil {
			continue
		}
		switch strings.TrimSpace(string(vendor)) {
		case pciVendorNVIDIA:
			return "", fmt.Errorf("nvidia gpus are not supported yet — see steam.md for manual setup")
		case pciVendorAMD:
			amd = true
		case pciVendorIntel:
			intel = true
		}
	}

	switch {
	case amd:
		return "amd", nil
	case intel:
		return "intel", nil
	default:
		return "", fmt.Errorf("no supported gpu found (looking for amd %s or intel %s display controllers)", pciVendorAMD, pciVendorIntel)
	}
}

func steamPackages(vendor string) []string {
	driverPackages := map[string][]string{
		"intel": {"vulkan-intel", "lib32-vulkan-intel"},
		"amd":   {"vulkan-radeon", "lib32-vulkan-radeon"},
	}

	// Multilib is still required even though Steam is now 64-bit: the Steam
	// runtime and many games still rely on 32-bit libraries and drivers.
	// https://gitlab.archlinux.org/archlinux/packaging/packages/steam/-/issues/34
	pkgs := []string{
		"ttf-liberation",
		"vulkan-tools",
		"lib32-mesa",
		"lib32-libpulse",
		"steam",
		"gamescope",
		"mangohud",
		"ntsync-autoload",
	}
	return append(pkgs, driverPackages[vendor]...)
}

// steam installs Steam + gamescope when cfg.Steam is set. The GPU vendor is
// auto-detected here (amd/intel); nvidia is unsupported (see steam.md).
func steam() task.Task {
	return task.Task{
		Name: "install_steam",
		RunFunc: func(cfg *config.Config) error {
			if !cfg.Steam {
				return nil
			}

			vendor, err := detectGPUVendor("/sys")
			if err != nil {
				return err
			}
			fmt.Println("detected gpu vendor:", vendor)

			changed, err := ensureMultilib("/etc/pacman.conf")
			if err != nil {
				return err
			}
			if changed {
				if _, err := steps.RunCmd("pacman", "-Syu", "--noconfirm"); err != nil {
					return err
				}
			}

			return steps.PacmanPackages(steamPackages(vendor))
		},
	}
}
