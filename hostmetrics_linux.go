package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const gib = 1 << 30

type hostProbe struct {
	total, busy  uint64
	diskCapacity int
	guests       map[string]processSample
}

type processSample struct {
	path         string
	start, ticks uint64
	rss          float64
}

func cpuCounters(data string) (total, busy uint64, cores int) {
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || !strings.HasPrefix(f[0], "cpu") {
			break
		}
		if f[0] != "cpu" {
			cores++
			continue
		}
		if len(f) < 9 {
			return 0, 0, 0
		}
		// Linux already includes guest ticks in user and nice.
		for i, s := range f[1:9] {
			n, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return 0, 0, 0
			}
			total += n
			if i != 3 && i != 4 {
				busy += n
			}
		}
	}
	return
}

func memoryUsage(data string) (used, capacity float64) {
	var total, available uint64
	var haveAvailable bool
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "kB" {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(f[1], 10, 64)
		case "MemAvailable:":
			var err error
			available, err = strconv.ParseUint(f[1], 10, 64)
			haveAvailable = err == nil
		}
	}
	if total == 0 || available > total || !haveAvailable {
		return 0, 0
	}
	return float64(total-available) / (1 << 20), float64(total) / (1 << 20)
}

// Resolve a process by the jail's unique root directory. Recheck that identity
// on every sample so PID reuse cannot charge a different process to a VM.
func (p *hostProbe) processes(dir string, ids []string) map[string]processSample {
	paths := map[string]string{}
	missing := map[uint64]string{}
	for _, id := range ids {
		root, err := os.Stat(dir + "/jails/firecracker/" + id + "/root")
		if err != nil {
			continue
		}
		if path := p.guests[id].path; path != "" {
			if current, err := os.Stat(path + "/root"); err == nil && os.SameFile(current, root) {
				paths[id] = path
				continue
			}
		}
		missing[root.Sys().(*syscall.Stat_t).Ino] = id
	}
	if len(missing) > 0 {
		roots, _ := filepath.Glob("/proc/[0-9]*/root")
		for _, link := range roots {
			current, err := os.Stat(link)
			if err != nil {
				continue
			}
			ino := current.Sys().(*syscall.Stat_t).Ino
			if id, ok := missing[ino]; ok {
				root, err := os.Stat(dir + "/jails/firecracker/" + id + "/root")
				if err == nil && os.SameFile(current, root) {
					paths[id] = filepath.Dir(link)
					delete(missing, ino)
					if len(missing) == 0 {
						break
					}
				}
			}
		}
	}
	result := map[string]processSample{}
	for id, path := range paths {
		data, err := os.ReadFile(path + "/stat")
		if err != nil {
			continue
		}
		line := string(data)
		// Process names are parenthesized and can contain spaces or parentheses.
		fields := strings.Fields(line[strings.LastIndexByte(line, ')')+1:])
		if len(fields) < 22 {
			continue
		}
		user, e1 := strconv.ParseUint(fields[11], 10, 64)
		kernel, e2 := strconv.ParseUint(fields[12], 10, 64)
		start, e3 := strconv.ParseUint(fields[19], 10, 64)
		rss, e4 := strconv.ParseUint(fields[21], 10, 64)
		if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
			result[id] = processSample{path, start, user + kernel, float64(rss) * float64(os.Getpagesize()) / gib}
		}
	}
	return result
}

func (p *hostProbe) read(dir string, ids []string) [3]hostPoint {
	var result [3]hostPoint
	stat, _ := os.ReadFile("/proc/stat")
	total, busy, cores := cpuCounters(string(stat))
	ram, _ := os.ReadFile("/proc/meminfo")
	result[1].Total, result[1].Capacity = memoryUsage(string(ram))
	var fs unix.Statfs_t
	p.diskCapacity = 0
	if unix.Statfs(dir, &fs) == nil {
		p.diskCapacity = int(fs.Bavail * uint64(fs.Bsize) >> 30)
		result[2].Capacity = float64(fs.Blocks) * float64(fs.Bsize) / gib
		result[2].Total = float64(fs.Blocks-fs.Bfree) * float64(fs.Bsize) / gib
	}
	current := p.processes(dir, ids)
	cpu, memory, disks := map[string]float64{}, map[string]float64{}, map[string]float64{}
	if p.total > 0 && total > p.total && busy >= p.busy && busy-p.busy <= total-p.total {
		scale := float64(cores) / float64(total-p.total)
		result[0].Capacity = float64(cores)
		result[0].Total = float64(busy-p.busy) * scale
		for id, g := range current {
			// A VM started during this interval has no previous counter.
			prev := p.guests[id]
			ticks := g.ticks
			if g.start == prev.start && g.path == prev.path && ticks >= prev.ticks {
				ticks -= prev.ticks
			}
			cpu[id] = float64(ticks) * scale
		}
	}
	for id, g := range current {
		memory[id] = g.rss
	}
	for _, id := range ids {
		var disk unix.Stat_t
		if unix.Stat(fmt.Sprintf("%s/disks/%s.ext4", dir, id), &disk) == nil {
			disks[id] = float64(disk.Blocks) * 512 / gib
			p.diskCapacity += int(disk.Blocks >> 21)
		}
	}
	for i, parts := range []map[string]float64{cpu, memory, disks} {
		result[i].Parts, _ = json.Marshal(parts)
	}
	p.diskCapacity = min(p.diskCapacity, int(result[2].Capacity))
	p.total, p.busy, p.guests = total, busy, current
	return result
}
