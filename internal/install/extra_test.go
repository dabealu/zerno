package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// makePCIDevice creates a fake sysfs pci device entry with the given class
// and vendor files.
func makePCIDevice(t *testing.T, root, slot, class, vendor string) {
	t.Helper()
	dir := filepath.Join(root, "bus", "pci", "devices", slot)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"class": class, "vendor": vendor} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetectGPUVendor(t *testing.T) {
	const (
		vgaIntel   = "0x030000"
		vgaAmd     = "0x030000"
		threeDAmd  = "0x030200"
		threeDNV   = "0x030200"
		netControl = "0x0c0310" // non-display class, must be ignored
	)

	tests := []struct {
		name    string
		devices func(*testing.T, string)
		want    string
		wantErr string
	}{
		{
			name: "intel igpu only",
			devices: func(t *testing.T, root string) {
				makePCIDevice(t, root, "0000:00:02.0", vgaIntel, pciVendorIntel)
			},
			want: "intel",
		},
		{
			name: "amd dgpu wins over intel igpu",
			devices: func(t *testing.T, root string) {
				makePCIDevice(t, root, "0000:00:02.0", vgaIntel, pciVendorIntel)
				makePCIDevice(t, root, "0000:01:00.0", threeDAmd, pciVendorAMD)
			},
			want: "amd",
		},
		{
			name: "amd apu only",
			devices: func(t *testing.T, root string) {
				makePCIDevice(t, root, "0000:05:00.0", vgaAmd, pciVendorAMD)
			},
			want: "amd",
		},
		{
			name: "optimus nvidia as 3d class is rejected",
			devices: func(t *testing.T, root string) {
				makePCIDevice(t, root, "0000:00:02.0", vgaIntel, pciVendorIntel)
				makePCIDevice(t, root, "0000:01:00.0", threeDNV, pciVendorNVIDIA)
			},
			wantErr: "nvidia gpus are not supported",
		},
		{
			name: "no display controllers",
			devices: func(t *testing.T, root string) {
				if err := os.MkdirAll(filepath.Join(root, "bus", "pci", "devices"), 0755); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "no supported gpu found",
		},
		{
			name: "non-display classes ignored",
			devices: func(t *testing.T, root string) {
				makePCIDevice(t, root, "0000:00:14.3", netControl, pciVendorIntel)
			},
			wantErr: "no supported gpu found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			tt.devices(t, root)

			got, err := detectGPUVendor(root)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("detectGPUVendor() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("detectGPUVendor() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("detectGPUVendor() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDetectGPUVendor_MissingSysFS(t *testing.T) {
	_, err := detectGPUVendor(filepath.Join(t.TempDir(), "nonexistent"))
	if err == nil {
		t.Error("detectGPUVendor() should fail when sysfs tree is missing")
	}
}

func TestEnsureMultilib(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		wantChanged     bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "already enabled",
			input: "[options]\nArchitecture = auto\n\n" +
				"[multilib]\nInclude = /etc/pacman.d/mirrorlist\n",
			wantContains: []string{"[multilib]\nInclude = /etc/pacman.d/mirrorlist"},
		},
		{
			name: "commented section uncommented",
			input: "[options]\n\n#[multilib]\n#Include = /etc/pacman.d/mirrorlist\n\n" +
				"#[multilib-testing]\n#Include = /etc/pacman.d/mirrorlist\n",
			wantChanged: true,
			wantContains: []string{
				"[multilib]\nInclude = /etc/pacman.d/mirrorlist\n",
				"#[multilib-testing]\n#Include = /etc/pacman.d/mirrorlist\n",
			},
			wantNotContains: []string{"#[multilib]\n"},
		},
		{
			name:            "missing section appended",
			input:           "[options]\nArchitecture = auto\n",
			wantChanged:     true,
			wantContains:    []string{"[options]\nArchitecture = auto\n\n[multilib]\nInclude = /etc/pacman.d/mirrorlist\n"},
			wantNotContains: []string{"[multilib]\nInclude = /etc/pacman.d/mirrorlist\n\n[multilib]"},
		},
		{
			name:            "commented header without include",
			input:           "#[multilib]\n\n[core]\nInclude = /etc/pacman.d/mirrorlist\n",
			wantChanged:     true,
			wantContains:    []string{"[multilib]\nInclude = /etc/pacman.d/mirrorlist\n"},
			wantNotContains: []string{"#[multilib]"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pacman.conf")
			if err := os.WriteFile(path, []byte(tt.input), 0644); err != nil {
				t.Fatal(err)
			}

			changed, err := ensureMultilib(path)
			if err != nil {
				t.Fatalf("ensureMultilib() error: %v", err)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			if !tt.wantChanged && content != tt.input {
				t.Errorf("unchanged config was rewritten:\ngot:  %q\nwant: %q", content, tt.input)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("content missing %q:\n%s", want, content)
				}
			}
			for _, unwanted := range tt.wantNotContains {
				if strings.Contains(content, unwanted) {
					t.Errorf("content unexpectedly contains %q:\n%s", unwanted, content)
				}
			}

			changed, err = ensureMultilib(path)
			if err != nil {
				t.Fatalf("second ensureMultilib() error: %v", err)
			}
			if changed {
				t.Error("second ensureMultilib() reported a change")
			}
			again, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(again) != content {
				t.Error("second ensureMultilib() rewrote the config")
			}
		})
	}
}

func TestSteamPackages(t *testing.T) {
	common := []string{
		"ttf-liberation",
		"vulkan-tools",
		"lib32-mesa",
		"lib32-libpulse",
		"steam",
		"gamescope",
		"mangohud",
		"ntsync-autoload",
	}
	removed := []string{"vulkan-icd-loader", "lib32-systemd", "lib32-pulseaudio"}

	drivers := map[string][]string{
		"intel": {"vulkan-intel", "lib32-vulkan-intel"},
		"amd":   {"vulkan-radeon", "lib32-vulkan-radeon"},
	}
	for vendor, wantDrivers := range drivers {
		t.Run(vendor, func(t *testing.T) {
			got := steamPackages(vendor)
			for _, pkg := range append(common, wantDrivers...) {
				if !slices.Contains(got, pkg) {
					t.Errorf("steamPackages(%q) missing %q: %v", vendor, pkg, got)
				}
			}
			for _, pkg := range removed {
				if slices.Contains(got, pkg) {
					t.Errorf("steamPackages(%q) should not include %q: %v", vendor, pkg, got)
				}
			}
			for _, pkg := range got {
				if pkg == "" {
					t.Errorf("steamPackages(%q) includes an empty package name", vendor)
				}
			}
		})
	}
}
