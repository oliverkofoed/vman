package main

import (
	"runtime/debug"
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
	WorkingBytes   *int64       `json:"workingBytes"`
}

// Only the admin view receives this snapshot. No log files, environment
// variables, command lines or guest console output are included.
func (s *Manager) diagnostics(now time.Time, free int64, diskErr error) *serverDiagnostics {
	l := s.live
	d := &serverDiagnostics{Controller: processBuild(), Runtime: l.runtimeBuild, Storage: l.dir}
	if !l.lastHeartbeat.IsZero() {
		d.LastHeartbeat = l.lastHeartbeat.Unix()
		d.RuntimeHealthy = now.Sub(l.lastHeartbeat) <= 15*time.Second
	}
	if diskErr == nil {
		remaining := s.uncommittedBytes(free)
		d.PendingBytes = free - (int64(s.Reserve.Disk) << 30) - remaining
		available := max(int64(0), remaining)
		d.WorkingBytes = &available
	}
	d.inspectHost()
	return d
}
