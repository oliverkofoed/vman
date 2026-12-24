package manager

import (
	"time"
)

func (s *Manager) guestExit(v *VM, now int64) {
	v.LastExit = "Firecracker exited unexpectedly"
	v.Problem = v.LastExit
	delete(s.live.last, v.ID)
	if p := s.live.Plans[v.ID]; p != nil {
		p.HealthySince = 0
	}
	delays := [...]int64{5, 15, 30, 60, 120}
	if v.Restart == "on-failure" && v.Attempts < len(delays) && v.Init != "failed" && (v.Expires == 0 || v.Expires > now) {
		v.Phase = "backoff"
		v.RetryAt = now + delays[v.Attempts]
		v.Attempts++
		s.record("Recovery scheduled", v.Name, v.Account, v.ID)
		return
	}
	v.releaseCPU()
	v.Phase = "failed"
	v.RetryAt = 0
	s.record("Failed", v.Name, v.Account, v.ID)
}

func (s *Manager) retryDue(v *VM) bool {
	if v.Phase != "backoff" {
		return true
	}
	if v.RetryAt > time.Now().Unix() {
		return false
	}
	v.RetryAt = 0
	v.Started = time.Now().Unix()
	v.Phase = "starting"
	v.Problem = ""
	s.record("Restarting", v.Name, v.Account, v.ID)
	s.checkpoint()
	return true
}
