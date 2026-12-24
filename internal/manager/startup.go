package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"vman/internal/identity"
)

type startupStatus struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
}

type startupConfig struct {
	root, dir, exe, cwd string
	args                []string
	reload              func() error
}

func hostStartup(dir string, args []string) *startupConfig {
	if _, e := os.Stat("/run/systemd/system"); e != nil {
		return nil
	}
	exe, e := os.Executable()
	if e != nil {
		return nil
	}
	cwd, e := os.Getwd()
	if e != nil {
		return nil
	}
	return &startupConfig{root: "/etc/systemd/system", dir: dir, exe: exe, cwd: cwd, args: args, reload: func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
	}}
}

const managerUnit = "vman.service"
const runtimeUnit = "vman-runtime.service"

func (b *startupConfig) marker() string { return "# Managed by VMAN " + identity.Digest(b.dir) + "\n" }
func (b *startupConfig) link() string   { return b.root + "/multi-user.target.wants/" + managerUnit }
func (b *startupConfig) status() *startupStatus {
	if b == nil {
		return &startupStatus{Reason: "Automatic startup requires systemd."}
	}
	complete := true
	for _, name := range []string{managerUnit, runtimeUnit} {
		path := b.root + "/" + name
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			complete = false
			if b.root == "/etc/systemd/system" {
				for _, dir := range []string{"/run/systemd/system", "/usr/local/lib/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"} {
					if _, err := os.Lstat(dir + "/" + name); !os.IsNotExist(err) {
						return &startupStatus{Reason: "VMAN service files are managed outside this dashboard."}
					}
				}
			}
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return &startupStatus{Reason: "VMAN service files are managed outside this dashboard."}
		}
		data, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(data), b.marker()) {
			return &startupStatus{Reason: "VMAN service files are managed outside this dashboard."}
		}
	}
	target, err := os.Readlink(b.link())
	if os.IsNotExist(err) {
		return &startupStatus{}
	}
	if err != nil || target != "../"+managerUnit {
		return &startupStatus{Reason: "The startup link is managed outside this dashboard."}
	}
	if !complete {
		return &startupStatus{Reason: "Startup configuration is incomplete. Check VMAN service files on the host."}
	}
	return &startupStatus{Enabled: true}
}

// Only the running executable and its parsed launch flags are used. The
// dashboard can request a boolean change, never a command or a path.
func (b *startupConfig) units() (map[string]string, error) {
	quote := func(s string) string {
		return `"` + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "$", "$$").Replace(s) + `"`
	}
	for _, s := range append([]string{b.exe, b.dir, b.cwd}, b.args...) {
		if strings.ContainsAny(s, "\n\r\x00") {
			return nil, errors.New("invalid startup argument")
		}
	}
	if !filepath.IsAbs(b.exe) || !filepath.IsAbs(b.dir) || !filepath.IsAbs(b.cwd) || strings.ContainsAny(b.exe+b.dir+b.cwd, " \t$%\\\"") {
		return nil, errors.New("use simple absolute paths for VMAN, storage and working directory")
	}
	makeUnit := func(description, deps, command string) string {
		return b.marker() + fmt.Sprintf(`[Unit]
Description=VMAN %s
RequiresMountsFor=%s %s %s
StartLimitIntervalSec=0
%s
[Service]
Type=exec
WorkingDirectory=%s
Environment=HOME=%s TMPDIR=%s/tmp
UMask=0077
LimitCORE=0
ExecStart=%s %s
Restart=always
RestartSec=5
KillMode=mixed
TimeoutStopSec=120
`, description, b.exe, b.dir, b.cwd, deps, b.cwd, b.dir, b.dir, b.exe, command)
	}
	args := "serve --external-runtime --dir " + quote(b.dir)
	for _, arg := range b.args {
		args += " " + quote(arg)
	}
	return map[string]string{
		runtimeUnit: makeUnit("guest runtime", "", "runtime --dir "+quote(b.dir)),
		managerUnit: makeUnit("dashboard and API", "Wants=network-online.target vman-runtime.service\nAfter=network-online.target vman-runtime.service\n", args) + "\n[Install]\nWantedBy=multi-user.target\n",
	}, nil
}

func (b *startupConfig) set(enabled bool) error {
	st := b.status()
	if st.Reason != "" {
		return errors.New(st.Reason)
	}
	if st.Enabled == enabled {
		return nil
	}
	if enabled {
		units, err := b.units()
		if err != nil {
			return err
		}
		for _, name := range []string{runtimeUnit, managerUnit} {
			if err = writeUnit(b.root, name, units[name]); err != nil {
				return err
			}
		}
		if err = os.MkdirAll(filepath.Dir(b.link()), 0755); err != nil {
			return err
		}
		if err = os.Symlink("../"+managerUnit, b.link()); err != nil {
			return err
		}
	} else if err := os.Remove(b.link()); err != nil {
		return err
	}
	if err := b.reload(); err != nil {
		if enabled {
			os.Remove(b.link())
		} else {
			os.Symlink("../"+managerUnit, b.link())
		}
		return fmt.Errorf("systemd could not reload VMAN services: %w", err)
	}
	return nil
}

func writeUnit(root, name, data string) error {
	f, e := os.CreateTemp(root, ".vman-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.WriteString(data); e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), root+"/"+name)
}
