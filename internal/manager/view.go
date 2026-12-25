package manager

import (
	"os"
	"slices"
	"syscall"
	"time"

	"vman/internal/metrics"
	"vman/internal/storage"
)

func filter[T any](items []T, keep func(T) bool) []T {
	out := make([]T, 0, len(items))
	for _, item := range items {
		if keep(item) {
			out = append(out, item)
		}
	}
	return out
}

type dashboardView struct {
	State
	Actor        string             `json:"actor"`
	HostHistory  metrics.History    `json:"hostHistory,omitempty"`
	Diagnostics  *serverDiagnostics `json:"diagnostics,omitempty"`
	Admin        bool               `json:"admin"`
	WholeCores   int                `json:"wholeCores"`
	Hardware     [3]int             `json:"hardware"`
	History      any                `json:"history"`
	Health       any                `json:"health"`
	Address      string             `json:"address"`
	Unavailable  string             `json:"unavailable"`
	DiskPressure string             `json:"diskPressure"`
	FreeBytes    int64              `json:"freeBytes"`
}

func (s *Manager) view(id string) dashboardView {
	st := s.State
	st.Archive = nil
	admin := s.isAdmin(id)
	var host metrics.History
	var diag *serverDiagnostics
	free, diskErr := storage.FreeBytes(s.live.dir)
	space := s.diskSpace(free, diskErr, "")
	if admin {
		diag = s.diagnostics(time.Now(), space)
		host = metrics.ReadHistory(s.live.db)
		st.Startup = s.live.startup.status()
	}
	allow := func(a string) bool { return a == id || admin }
	st.Accounts = filter(st.Accounts, func(a Account) bool { return allow(a.ID) })
	st.Events = filter(st.Events, func(a Event) bool { return allow(a.Account) })
	st.VMs = filter(st.VMs, func(a VM) bool { return allow(a.Account) })
	st.Images = filter(st.Images, func(a Image) bool { return a.Owner == "" || a.Owner == id })
	st.Routes = filter(st.Routes, func(a Route) bool { return a.Account == id })
	st.Agents = filter(st.Agents, func(a Grant) bool { return a.Account == id })
	st.Tokens = filter(st.Tokens, func(a Token) bool { return a.Account == id })
	for i := range st.VMs {
		v := &st.VMs[i]
		if f, e := os.Stat(s.disk(v.ID)); e == nil {
			if stat, ok := f.Sys().(*syscall.Stat_t); ok {
				v.DiskBytes = stat.Blocks * 512
			}
			v.DiskReady = f.Size() == int64(v.Disk)<<30 && v.Phase != "resizing"
		}
	}
	health := map[string]bool{}
	for _, r := range st.Routes {
		for _, t := range r.Targets {
			health[t.key()] = s.live.healthy[t.key()]
		}
	}
	return dashboardView{st, id, host, diag, admin, len(s.live.cpus.Cores), s.live.capacity.values(), s.history(st.VMs), health, "", s.live.unavailable, space.pressure, free}
}

func (s *Manager) find(id string) *VM {
	i := slices.IndexFunc(s.VMs, func(v VM) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return &s.VMs[i]
}
