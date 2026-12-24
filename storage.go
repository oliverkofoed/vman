package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Set by the server build. Local UI previews default to in-memory state.
var defaultMachinesDir string

const snapshotName = "vman-preview.json"

type machineSnapshot struct {
	Version int   `json:"version"`
	Next    int   `json:"next"`
	State   State `json:"state"`
}

// Only the mock inventory is persisted. Keep bearer credentials, grant
// metadata, and one-time secrets out of the machine inventory.
func (s *Manager) openInventory(dir string) error {
	if dir == "" {
		return nil
	}
	if !filepath.IsAbs(dir) {
		return errors.New("machine storage must be an absolute path")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if resolved != filepath.Clean(dir) {
		return errors.New("machine storage must not traverse symlinks")
	}
	d, err := os.Open(resolved)
	if err != nil {
		return err
	}
	if err = syscall.Flock(int(d.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		d.Close()
		return fmt.Errorf("cannot lock machine directory %s: %w", resolved, err)
	}
	s.inventory = d
	path := filepath.Join(resolved, snapshotName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s.saveInventory()
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular machine inventory file")
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var disk machineSnapshot
	disk.State.DiskLimits = defaultDiskLimits
	if err = json.Unmarshal(payload, &disk); err != nil {
		return err
	}
	if disk.Version != 1 || disk.Next < 30 || len(disk.State.Accounts) == 0 || disk.State.Accounts[0].ID != owner {
		return errors.New("invalid VMAN preview inventory")
	}
	s.State = disk.State
	s.normalizeModes()
	s.next = disk.Next
	return s.expire()
}

func (s *Manager) saveInventory() error {
	if s.inventory == nil {
		return nil
	}
	state := s.State
	state.Tokens = []Token{}
	state.Agents = nil
	dir := s.inventory.Name()
	tmp, err := os.CreateTemp(dir, ".vman-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(machineSnapshot{1, s.next, state})
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, snapshotName)); err != nil {
		return err
	}
	return s.inventory.Sync()
}
