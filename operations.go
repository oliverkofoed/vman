package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

// A resize intent is checkpointed with its target allocation. The worker
// replaces the backing file atomically and never shrinks the original disk.
type diskChange struct {
	Inode        uint64
	Old          Resources
	Mode, Policy string
}

func (q *Action) checkOptions() error {
	if q.Restart == "" {
		q.Restart = "manual"
	}
	if q.Restart != "manual" && q.Restart != "on-failure" {
		return errors.New("invalid restart policy")
	}
	if q.DiskPolicy == "" {
		q.DiskPolicy = "guaranteed"
	}
	if q.DiskPolicy != "guaranteed" && q.DiskPolicy != "thin" {
		return errors.New("choose guaranteed or thin storage")
	}
	if q.UserData != "" && (len(q.UserData) > 32768 || strings.ContainsRune(q.UserData, 0) || !(strings.HasPrefix(q.UserData, "#!") || strings.HasPrefix(q.UserData, "#cloud-config"))) {
		return errors.New("cloud-init accepts up to 32 KiB of #cloud-config or a #! script")
	}
	return nil
}
func (s *Manager) policy(q Action, admin bool) (VM, error) {
	v := s.find(q.ID)
	if v == nil || v.Account != q.Actor && !admin {
		return VM{}, errors.New("VM not found")
	}
	if q.Restart != "manual" && q.Restart != "on-failure" {
		return VM{}, errors.New("invalid restart policy")
	}
	v.Restart = q.Restart
	if v.Restart == "manual" && v.Phase == "backoff" {
		v.Phase = "failed"
		v.releaseCPU()
		v.RetryAt = 0
	}
	s.record("Restart policy changed", v.Name, v.Account, v.ID)
	return *v, nil
}
func (s *Manager) isSource(id string) bool {
	if s.live != nil {
		for dest, p := range s.live.Plans {
			if p.Source == id && s.find(dest) != nil && (s.find(dest).Phase == "starting" || s.live.busy[dest]) {
				return true
			}
		}
	}
	return false
}
func (s *Manager) stopped(v *VM) bool {
	return v.Started == 0 && (s.live == nil || v.Phase == "stopped" && !s.live.busy[v.ID] && !s.isSource(v.ID))
}
func (s *Manager) prepareClone(q *Action) error {
	v := s.find(q.ID)
	if v == nil || v.Account != q.Actor || !s.stopped(v) {
		return errors.New("select an idle, stopped VM in your account")
	}
	if s.live != nil && (v.GuestVersion < 2 || !s.live.Plans[v.ID].Provisioned) {
		return errors.New("boot with VMAN guest v2 before cloning")
	}
	if q.CPUMode == "" {
		q.CPUMode = v.CPUMode
	}
	if q.Disk == 0 {
		q.Disk = v.Disk
	}
	if q.Disk < v.Disk {
		return errors.New("clone disk cannot be smaller than its source")
	}
	if q.CPU == 0 {
		q.CPU = v.CPU
	}
	if q.RAM == 0 {
		q.RAM = v.RAM
	}
	q.source = v.ID
	q.Image = v.Image
	q.Op = "create"
	return nil
}
func (s *Manager) resize(q Action, admin bool) (VM, error) {
	v := s.find(q.ID)
	if v == nil || v.Account != q.Actor && !admin || !s.stopped(v) {
		return VM{}, errors.New("stop the VM and wait for disk operations to finish")
	}
	old := *v
	next := old
	if q.CPU != 0 {
		next.CPU = q.CPU
	}
	if q.RAM != 0 {
		next.RAM = q.RAM
	}
	if q.Disk != 0 {
		next.Disk = q.Disk
	}
	if q.CPUMode != "" {
		next.CPUMode = q.CPUMode
	}
	if q.DiskPolicy != "" {
		next.DiskPolicy = q.DiskPolicy
	}
	if next.DiskPolicy == "" {
		next.DiskPolicy = "thin"
	}
	if next.Disk < old.Disk || next.Disk > 8192 || next.CPU < 1 || next.CPU > 64 || next.RAM < 1 || next.RAM > 512 {
		return VM{}, errors.New("invalid size or attempted disk shrink")
	}
	if next.DiskPolicy != "thin" && next.DiskPolicy != "guaranteed" || old.DiskPolicy == "guaranteed" && next.DiskPolicy == "thin" {
		return VM{}, errors.New("cannot downgrade a guaranteed disk")
	}
	for _, a := range s.Accounts {
		if a.ID == v.Account {
			if e := a.permits(next.CPUMode); e != nil {
				return VM{}, e
			}
			if next.CPU > a.CPU || next.RAM > a.RAM {
				return VM{}, errors.New("requested size exceeds account limits")
			}
		}
	}
	if s.live != nil {
		p := s.live.Plans[v.ID]
		if p == nil || !p.Provisioned {
			return VM{}, errors.New("VM disk is not ready")
		}
		if next.CPU > s.live.capacity.CPU || next.RAM > s.live.capacity.RAM-s.Reserve.RAM {
			return VM{}, errors.New("requested size exceeds host capacity")
		}
		if next.CPUMode == dedicatedCPU && next.CPU > len(s.live.cpus.Cores) {
			return VM{}, errors.New("not enough whole cores")
		}
	}
	s.trackSize(old)
	*v = next
	if err := s.capacity(s.Accounts, s.VMs, s.Reserve, s.Factor); err != nil {
		*v = old
		return VM{}, err
	}
	if s.live != nil && (old.Disk != next.Disk || old.DiskPolicy != next.DiskPolicy) {
		if e := s.checkSpace(int64(next.Disk) << 30); e != nil {
			*v = old
			return VM{}, e
		}
		f, err := os.Stat(s.disk(v.ID))
		if err != nil {
			*v = old
			return VM{}, err
		}
		s.live.Plans[v.ID].SizeChange = &diskChange{f.Sys().(*syscall.Stat_t).Ino, old.Resources, old.CPUMode, old.DiskPolicy}
		v.Phase = "resizing"
		v.Problem = ""
	}
	if v.Phase != "resizing" {
		s.trackSize(*v)
	}
	s.record("Resize requested", v.Name, v.Account, v.ID)
	return *v, nil
}

func (s *Manager) resizeDisk(v *VM, p *plan) {
	id := v.ID
	if p.SizeChange == nil {
		v.Phase = "failed"
		v.Problem = "missing resize intent"
		s.checkpoint()
		return
	}
	size := int64(v.Disk) << 30
	policy := v.DiskPolicy
	disk := s.disk(id)
	original := p.SizeChange.Inode
	headroom := int64(s.Reserve.Disk) << 30
	s.Unlock()
	// A renamed staging file has a new inode. An interrupted controller can
	// recognize a completed commit without reserving another copy.
	st, err := os.Stat(disk)
	if err == nil && st.Sys().(*syscall.Stat_t).Ino == original {
		_, err = makeDisk(disk, disk, size, policy, true, headroom)
	}
	if err == nil {
		st, err = os.Stat(disk)
		if err == nil && st.Size() != size {
			err = errors.New("unexpected backing file length")
		}
	}
	s.Lock()
	v = s.find(id)
	p = s.live.Plans[id]
	intent := p.SizeChange
	p.SizeChange = nil
	if v.Phase == "deleting" {
		s.checkpoint()
		return
	}
	v.Phase = "stopped"
	if err != nil {
		st, e := os.Stat(disk)
		if e == nil && st.Size() == int64(intent.Old.Disk)<<30 {
			v.Resources, v.CPUMode, v.DiskPolicy = intent.Old, intent.Mode, intent.Policy
		}
		v.Problem = err.Error()
		s.record("Resize failed", v.Name, v.Account, id)
	} else {
		s.trackSize(*v)
		v.Filesystem = "pending"
		s.record("Resized", v.Name, v.Account, id)
	}
	s.checkpoint()
}

func (s *Manager) workingSpace() (int64, error) {
	l := s.live
	free, err := freeBytes(l.dir)
	if err != nil {
		return 0, err
	}
	return s.uncommittedBytes(free), nil
}

func (s *Manager) uncommittedBytes(free int64) int64 {
	l := s.live
	available := free - (int64(s.Reserve.Disk) << 30) - l.transfers
	for _, v := range s.VMs {
		p := l.Plans[v.ID]
		if p != nil && p.SizeChange != nil {
			available -= int64(v.Disk) << 30
		} else if p != nil && !p.Provisioned && v.Phase == "starting" {
			available -= s.diskCost(v.Disk, v.Image, v.DiskPolicy, p.Source)
		}
	}
	return available
}
func (s *Manager) checkSpace(need int64) error {
	available, err := s.workingSpace()
	if err != nil {
		return err
	}
	if available < need {
		return fmt.Errorf("disk operation needs %.1f GiB of working space, %.1f GiB available after reservations", float64(need)/(1<<30), float64(max(available, 0))/(1<<30))
	}
	return nil
}
func (s *Manager) diskCost(gib int, image, policy, source string) int64 {
	if policy == "thin" && source == "" {
		return s.live.Assets[image].Bytes
	}
	return int64(gib) << 30
}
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
