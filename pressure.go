package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type DiskLimits struct {
	Warning  int `json:"warningGiB"`
	Critical int `json:"criticalGiB"`
}

var defaultDiskLimits = DiskLimits{Warning: 10, Critical: 4}

func (limits DiskLimits) validate() error {
	if limits.Critical < 1 || limits.Warning <= limits.Critical || limits.Warning > 100000000 {
		return errors.New("disk warning must exceed the critical limit, which must be at least 1 GiB")
	}
	return nil
}

func (limits DiskLimits) pressure(working int64, err error) string {
	switch {
	case err != nil:
		return "unknown"
	case working <= int64(limits.Critical)<<30:
		return "critical"
	case working < int64(limits.Warning)<<30:
		return "warning"
	default:
		return "normal"
	}
}

func (s *Manager) diskFloor() int64 {
	return (int64(s.Reserve.Disk) + int64(s.DiskLimits.Critical)) << 30
}

func (s *Manager) diskCost(gib int, image, policy, source string) int64 {
	if policy == "thin" && source == "" {
		return s.live.Assets[image].Bytes
	}
	return int64(gib) << 30
}

// An uncached base image needs space in addition to the VM's private disk.
// Once a transfer starts, transfers already includes that reservation.
func (s *Manager) cacheCost(image string) int64 {
	l := s.live
	a := l.Assets[image]
	if a.URL == "" || l.downloads[image] != nil {
		return 0
	}
	if _, err := os.Stat(s.imagePath(image)); err == nil {
		return 0
	}
	return a.Bytes
}

// Called under the manager lock. When claiming a queued cache reservation,
// omit that image from the pending sum so the request pays for it only once.
func (s *Manager) pendingBytes(claim string) int64 {
	l := s.live
	pending := l.transfers
	counted := map[string]bool{claim: true}
	for _, v := range s.VMs {
		p := l.Plans[v.ID]
		if p != nil && p.SizeChange != nil {
			pending += int64(v.Disk) << 30
		} else if p != nil && !p.Provisioned && v.Phase == "starting" {
			pending += s.diskCost(v.Disk, v.Image, v.DiskPolicy, p.Source)
			if p.Source == "" && !counted[v.Image] {
				pending += s.cacheCost(v.Image)
				counted[v.Image] = true
			}
		}
	}
	return pending
}

type diskSpace struct {
	working, pending int64
	pressure         string
}

func (s *Manager) diskSpace(free int64, err error, claim string) diskSpace {
	pending := s.pendingBytes(claim)
	working := free - (int64(s.Reserve.Disk) << 30) - pending
	return diskSpace{working, pending, s.DiskLimits.pressure(working, err)}
}

// Admission is evaluated on every request, independently of dashboard polling.
func (s *Manager) allocatableSpace(claim string) (int64, error) {
	free, err := freeBytes(s.live.dir)
	if err != nil {
		return 0, errors.New("cannot measure free disk space, new allocations are paused")
	}
	space := s.diskSpace(free, nil, claim)
	if space.pressure == "critical" {
		return 0, fmt.Errorf("critical disk pressure: free space must exceed %d GiB after reservations", s.DiskLimits.Critical)
	}
	return space.working - (int64(s.DiskLimits.Critical) << 30), nil
}

func (s *Manager) checkSpace(need int64, claim string) error {
	available, err := s.allocatableSpace(claim)
	if err != nil {
		return err
	}
	if available < need {
		return fmt.Errorf("disk operation needs %.1f GiB, only %.1f GiB available after reservations and the %d GiB safety margin", float64(need)/(1<<30), float64(available)/(1<<30), s.DiskLimits.Critical)
	}
	return nil
}

func (s *Manager) checkProvision(gib int, image, policy, source string) error {
	cost := s.diskCost(gib, image, policy, source)
	if source != "" {
		return s.checkSpace(cost, "")
	}
	return s.checkSpace(cost+s.cacheCost(image), image)
}

// Recheck physical headroom outside the manager lock when a queued worker
// starts and before committing a staged file. Other host processes can write
// to the same filesystem while VMAN is copying data.
func checkHeadroom(dir string, minimum int64) error {
	free, err := freeBytes(dir)
	if err != nil || free < minimum {
		return errDiskPressure
	}
	return nil
}

var errDiskPressure = errors.New("insufficient free disk after host reserve and safety margin")

// During long uploads, extraction and sparse copies, recheck free space at
// least every 32 MiB. Guaranteed disks already own their preallocated extents.
type diskWriter struct {
	file                *os.File
	headroom, remaining int64
}

func (w *diskWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		free, err := freeBytes(filepath.Dir(w.file.Name()))
		if err != nil || free-w.headroom < int64(len(b)) {
			return 0, errDiskPressure
		}
		w.remaining = min(free-w.headroom, 32<<20)
	}
	n, err := w.file.Write(b)
	w.remaining -= int64(n)
	return n, err
}
