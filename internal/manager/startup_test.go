package manager

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartupSettings(t *testing.T) {
	s := testManager(t)
	root := t.TempDir()
	reloads := 0
	b := &startupConfig{root: root, dir: "/data/machines", exe: "/data/vman/vman", cwd: "/data/vman", args: []string{"--https-host=host.example.org", "--port=9443", "--cert=/data/key %i $user"}, reload: func() error { reloads++; return nil }}
	s.live.startup = b
	friend := Account{Name: "Member", Email: "member@example.com", Resources: Resources{1, 1, 6}}
	dashboard(t, s, testOwner, Action{Op: "account", Person: friend}, 200)
	enabled := true
	q := Action{Op: "startup", Actor: liveOwner, Enabled: &enabled}
	dashboard(t, s, friend.Email, q, 422)
	if b.status().Enabled || reloads != 0 {
		t.Fatal("member changed startup")
	}
	dashboard(t, s, testOwner, q, 200)
	if !b.status().Enabled || reloads != 1 {
		t.Fatal("not enabled")
	}
	data, err := os.ReadFile(root + "/" + managerUnit)
	if err != nil || !strings.Contains(string(data), `"--cert=/data/key %%i $$user"`) || !strings.Contains(string(data), "--external-runtime") {
		t.Fatal("invalid manager unit", string(data), err)
	}
	enabled = false
	dashboard(t, s, testOwner, q, 200)
	if b.status().Enabled || reloads != 2 {
		t.Fatal("not disabled")
	}
	b.reload = func() error { return errors.New("reload failed") }
	if b.set(true) == nil || b.status().Enabled {
		t.Fatal("failed enable was not rolled back")
	}
	if err = os.WriteFile(root+"/"+runtimeUnit, []byte("existing unit"), 0600); err != nil {
		t.Fatal(err)
	}
	if b.set(true) == nil {
		t.Fatal("replaced foreign unit")
	}
}

func TestVerifyUnits(t *testing.T) {
	if os.Getenv("VMAN_VERIFY_UNITS") == "" {
		t.Skip("requires systemd-analyze")
	}
	root := t.TempDir()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	b := &startupConfig{root: root, dir: root, cwd: root, exe: exe, args: []string{"--https-host=host.example.org", "--port=9443"}, reload: func() error { return nil }}
	if e = b.set(true); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command("systemd-analyze", "verify", filepath.Join(root, managerUnit), filepath.Join(root, runtimeUnit))
	cmd.Env = append(os.Environ(), "SYSTEMD_UNIT_PATH="+root+":")
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	} else {
		t.Log(string(out))
	}
}
