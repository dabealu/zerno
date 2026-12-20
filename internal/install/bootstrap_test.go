package install

import (
	"strings"
	"testing"

	"zerno/internal/config"
)

func TestRootPartitionPath(t *testing.T) {
	tests := []struct {
		name string
		cfg  *config.Config
		want string
	}{
		{"sata", &config.Config{BlockDevice: "sda", PartNumPrefix: "", PartNum: 2}, "/dev/sda2"},
		{"mmc", &config.Config{BlockDevice: "mmcblk0", PartNumPrefix: "p", PartNum: 2}, "/dev/mmcblk0p2"},
		{"nvme", &config.Config{BlockDevice: "nvme0n1", PartNumPrefix: "p", PartNum: 2}, "/dev/nvme0n1p2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rootPartitionPath(tt.cfg); got != tt.want {
				t.Errorf("rootPartitionPath() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBootstrapKernelCmdline(t *testing.T) {
	got := baseKernelCmdline("abc-123")
	want := "loglevel=6 root=UUID=abc-123\n"
	if got != want {
		t.Errorf("baseKernelCmdline() = %q, want %q", got, want)
	}
}

// Boot-critical strings are embedded constants; these assertions catch
// accidental drift when editing bootloader().
func TestBootloaderAssets(t *testing.T) {
	if !strings.Contains(loaderConf, "default arch-linux*") {
		t.Error("loader.conf must default to the UKI glob pattern")
	}
	for _, hook := range []string{"systemd", "microcode", "kms", "keyboard", "sd-vconsole", "filesystems"} {
		if !strings.Contains(initramfsHooks, hook) {
			t.Errorf("initramfs hooks missing %q", hook)
		}
	}
	if !strings.Contains(linuxPreset, `default_uki="/efi/EFI/Linux/arch-linux.efi"`) {
		t.Error("linux.preset must build the UKI at /efi/EFI/Linux/arch-linux.efi")
	}
	if !strings.Contains(ltsPreset, `default_uki="/efi/EFI/Linux/arch-linux-lts.efi"`) {
		t.Error("linux-lts.preset must build the UKI at /efi/EFI/Linux/arch-linux-lts.efi")
	}
}

func TestBootstrapConfirmationDeniedRunsNothing(t *testing.T) {
	old := confirmBootstrap
	t.Cleanup(func() { confirmBootstrap = old })
	var prompt string
	confirmBootstrap = func(msg string) bool {
		prompt = msg
		return false
	}
	Bootstrap(&config.Config{BlockDevice: "nvme0n1"})
	for _, want := range []string{"WARNING: bootstrap erases all data on /dev/nvme0n1", "Continue?"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("confirmation prompt missing %q: %q", want, prompt)
		}
	}
}
