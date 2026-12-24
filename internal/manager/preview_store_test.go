package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInventoryRestart(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &Manager{}
	s.reset()
	if err = s.openInventory(dir); err != nil {
		t.Fatal(err)
	}
	v, err := s.apply(Action{Actor: owner, Op: "create", Image: "debian-stable", Name: "saved", Resources: Resources{1, 1, 6}})
	if err != nil {
		t.Fatal(err)
	}
	id := v.(VM).ID
	if _, err = s.apply(Action{Op: "open-agent", Actor: owner}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.apply(Action{Op: "stop", ID: id}); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(dir, snapshotName))
	if err != nil || strings.Contains(string(file), "vman_demo_") {
		t.Fatal("missing or unsafe inventory")
	}
	restored := &Manager{}
	restored.reset()
	if restored.openInventory(dir) == nil {
		t.Fatal("concurrent writers accepted")
	}
	s.inventory.Close()
	if err = restored.openInventory(dir); err != nil {
		t.Fatal(err)
	}
	defer restored.inventory.Close()
	if restored.VMs[0].ID != id || restored.VMs[0].Started != 0 || restored.next != s.next || len(restored.Agents) > 0 {
		t.Fatal("bad restore")
	}
}

func TestRejectStorageSymlinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "other")
	if err = os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	s := &Manager{}
	s.reset()
	if s.openInventory(link) == nil {
		t.Fatal("symlink accepted")
	}
}
