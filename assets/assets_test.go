package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zerno/internal/config"
)

func TestRestore(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "bashrc")

	err := Restore("files/bashrc", dst)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	if _, err := os.Stat(dst); os.IsNotExist(err) {
		t.Error("Restore() did not create file")
	}

	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	embedded, err := assetsDir.ReadFile("files/bashrc")
	if err != nil {
		t.Fatalf("ReadFile() embedded error = %v", err)
	}

	if string(data) != string(embedded) {
		t.Errorf("Restore() content mismatch")
	}
}

func TestRestoreTemplate(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "hosts")

	cfg := &config.Config{Hostname: "testhost"}

	err := RestoreTemplate("base/hosts.tpl", dst, cfg)
	if err != nil {
		t.Fatalf("RestoreTemplate() error = %v", err)
	}

	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	content := string(data)

	if content == "" {
		t.Error("RestoreTemplate() produced empty file")
	}

	if strings.Contains(content, "{{.Hostname}}") {
		t.Error("RestoreTemplate() did not replace {{.Hostname}}")
	}

	if !strings.Contains(content, "testhost") {
		t.Errorf("RestoreTemplate() did not substitute hostname, got: %s", content)
	}
}

func TestRestoreTemplate_NilDataError(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "hosts")

	err := RestoreTemplate("base/hosts.tpl", dst, nil)
	if err == nil {
		t.Error("RestoreTemplate(nil) should return error")
	}
}

func TestRestore_NonexistentAsset(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "output")

	err := Restore("nonexistent/file", dst)
	if err == nil {
		t.Error("Restore() should return error for nonexistent asset")
	}
}

func TestRestoreTemplate_NonexistentAsset(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "output")

	err := RestoreTemplate("nonexistent/file", dst, &config.Config{})
	if err == nil {
		t.Error("RestoreTemplate() should return error for nonexistent asset")
	}
}

func TestRestore_CreatesDirs(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "nested/sub/dir/bashrc")

	err := Restore("files/bashrc", dst)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	if _, err := os.Stat(dst); os.IsNotExist(err) {
		t.Error("Restore() did not create nested directories")
	}
}

func TestRestoreDir(t *testing.T) {
	tmp := t.TempDir()
	dst := filepath.Join(tmp, "nvim")

	if err := RestoreDir("nvim", dst); err != nil {
		t.Fatalf("RestoreDir() error = %v", err)
	}

	for _, p := range []string{
		"init.lua",
		"lua/config/options.lua",
		"lua/config/keymaps.lua",
		"lua/plugins/treesitter.lua",
	} {
		if _, err := os.Stat(filepath.Join(dst, p)); err != nil {
			t.Errorf("RestoreDir() missing %s: %v", p, err)
		}
	}
}

func TestRestoreDir_NonexistentAsset(t *testing.T) {
	if err := RestoreDir("does-not-exist", t.TempDir()); err == nil {
		t.Error("RestoreDir() should return error for nonexistent asset dir")
	}
}

func TestReadme(t *testing.T) {
	content := Readme()
	if content == "" {
		t.Error("Readme() returned empty string")
	}
	if !strings.Contains(content, "zerno") {
		t.Error("Readme() should contain 'zerno'")
	}
}

func TestDeSDLVideoDriver(t *testing.T) {
	data, err := ReadFile("files/de")
	if err != nil {
		t.Fatalf("files/de missing from embedded assets: %v", err)
	}
	if !strings.Contains(string(data), "export SDL_VIDEODRIVER=wayland,x11") {
		t.Error("files/de: SDL_VIDEODRIVER should fall back to x11")
	}
}

func TestConfScriptsContent(t *testing.T) {
	navPy, err := ReadFile("conf/waybar-nav.py")
	if err != nil {
		t.Fatalf("conf/waybar-nav.py missing from embedded assets: %v", err)
	}
	content := string(navPy)
	if !strings.HasPrefix(content, "#!/usr/bin/env python3") {
		t.Error("waybar-nav.py: missing python shebang")
	}
	if !strings.Contains(content, `"i3-ipc"`) {
		t.Error("waybar-nav.py: i3-ipc magic missing (content corrupted?)")
	}
	if !strings.Contains(content, `\uee15`) {
		t.Error("waybar-nav.py: PUA escapes lost (stripped?)")
	}

	for _, script := range []string{"conf/waybar.sh", "conf/power-menu.sh", "conf/fav-apps.sh"} {
		data, err := ReadFile(script)
		if err != nil {
			t.Errorf("%s missing: %v", script, err)
			continue
		}
		if !strings.HasPrefix(string(data), "#!") {
			t.Errorf("%s: missing shebang", script)
		}
	}
}
