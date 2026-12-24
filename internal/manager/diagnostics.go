package manager

import (
	"os"
	"runtime/debug"
	"syscall"
	"time"
)

// install.sh supplies the checkout identity. Ordinary Go builds can use
// Go's embedded VCS metadata without running Git on a live server.
var buildVersion, buildRevision string
var processStart = time.Now()

type processInfo struct {
	Version  string `json:"version"`
	Revision string `json:"revision,omitempty"`
	Started  int64  `json:"started"`
}

func processBuild() processInfo {
	info := processInfo{Version: buildVersion, Revision: buildRevision, Started: processStart.Unix()}
	if info.Revision == "" {
		if meta, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range meta.Settings {
				if setting.Key == "vcs.revision" {
					info.Revision = setting.Value
				}
			}
		}
	}
	if info.Version == "" {
		info.Version = "development"
	}
	return info
}

type serverDiagnostics struct {
	Controller     processInfo  `json:"controller"`
	Runtime        *processInfo `json:"runtime,omitempty"`
	LastHeartbeat  int64        `json:"lastHeartbeat,omitempty"`
	RuntimeHealthy bool         `json:"runtimeHealthy"`
	HostUptime     int64        `json:"hostUptime,omitempty"`
	Kernel         string       `json:"kernel,omitempty"`
	Storage        string       `json:"storage"`
	Filesystem     string       `json:"filesystem,omitempty"`
	PendingBytes   int64        `json:"pendingBytes"`
	CacheBytes     int64        `json:"cacheBytes"`
	ImportBytes    int64        `json:"importBytes"`
	SnapshotBytes  int64        `json:"snapshotBytes"`
	WorkingBytes   *int64       `json:"workingBytes"`
}

// Only the admin view receives this snapshot. No log files, environment
// variables, command lines or guest console output are included.
func (s *Manager) diagnostics(now time.Time, space diskSpace) *serverDiagnostics {
	l := s.live
	d := &serverDiagnostics{Controller: processBuild(), Runtime: l.runtimeBuild, Storage: l.dir}
	if !l.lastHeartbeat.IsZero() {
		d.LastHeartbeat = l.lastHeartbeat.Unix()
		d.RuntimeHealthy = now.Sub(l.lastHeartbeat) <= 15*time.Second
	}
	if space.pressure != "unknown" {
		d.PendingBytes = space.pending
		available := max(int64(0), space.working)
		d.WorkingBytes = &available
	}
	for _, image := range s.Images {
		if !image.Cached {
			continue
		}
		f, err := os.Stat(s.imagePath(image.ID))
		if err != nil {
			continue
		}
		n := f.Sys().(*syscall.Stat_t).Blocks * 512
		switch image.Source {
		case "Catalog":
			d.CacheBytes += n
		case "VM snapshot":
			d.SnapshotBytes += n
		default:
			d.ImportBytes += n
		}
	}
	d.inspectHost()
	return d
}
