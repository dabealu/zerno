package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

type fileOwner struct {
	uid int
	gid int
	set bool
}

func statOwner(path string) fileOwner {
	info, err := os.Stat(path)
	if err != nil {
		return fileOwner{}
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileOwner{}
	}
	return fileOwner{uid: int(st.Uid), gid: int(st.Gid), set: true}
}

func desiredOwner(path, dir string) fileOwner {
	if owner := statOwner(path); owner.set {
		return owner
	}
	if os.Geteuid() != 0 {
		return fileOwner{}
	}
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" {
		if uid, gid, ok := LookupUserIDs(sudoUser); ok {
			return fileOwner{uid: uid, gid: gid, set: true}
		}
	}
	return statOwner(dir)
}

// SaveTo validates and atomically writes the configuration to path. The JSON
// is written to a temporary file in the same directory, assigned mode 0640
// (and existing/user ownership), synced and renamed into place. On error the
// previous file is left unchanged.
func (c *Config) SaveTo(path string) error {
	if c == nil {
		return errors.New("cannot save nil config")
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	dir := filepath.Dir(path)
	_, statErr := os.Stat(dir)
	dirExisted := !errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	owner := desiredOwner(path, dir)
	if !dirExisted && owner.set && os.Geteuid() == 0 {
		if err := os.Chown(dir, owner.uid, owner.gid); err != nil {
			return fmt.Errorf("chown config dir: %w", err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".parameters.json.tmp-*")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpName := tmp.Name()
	defer tmp.Close()
	defer os.Remove(tmpName)

	if owner.set && os.Geteuid() == 0 {
		if err := tmp.Chown(owner.uid, owner.gid); err != nil {
			return fmt.Errorf("chown temp config: %w", err)
		}
	}
	if err := tmp.Chmod(0640); err != nil {
		return fmt.Errorf("chmod temp config: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	return nil
}
