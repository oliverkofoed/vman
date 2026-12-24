package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func inspect(dir string) (Resources, string) {
	var info unix.Sysinfo_t
	unix.Sysinfo(&info)
	var st unix.Statfs_t
	unix.Statfs(dir, &st)
	cap := Resources{runtime.NumCPU(), int(info.Totalram * uint64(info.Unit) >> 30), int(st.Bavail * uint64(st.Bsize) >> 30)}
	if b, e := os.ReadFile("/sys/fs/cgroup/memory.max"); e == nil {
		if n, e := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64); e == nil {
			cap.RAM = min(cap.RAM, int(n>>30))
		}
	}
	if b, e := os.ReadFile("/sys/fs/cgroup/cpu.max"); e == nil {
		var q, p int
		if _, e = fmt.Sscan(string(b), &q, &p); e == nil && p > 0 {
			cap.CPU = min(cap.CPU, max(1, q/p))
		}
	}
	// Count space already committed to VM disks when re-opening an existing store.
	files, _ := filepath.Glob(dir + "/disks/vm-*.ext4")
	for _, file := range files {
		var s unix.Stat_t
		if unix.Stat(file, &s) == nil {
			cap.Disk += int(s.Blocks >> 21)
		}
	}
	if runtime.GOARCH != "amd64" {
		return cap, "the bundled runtime requires linux/amd64"
	}
	f, e := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if e != nil {
		return cap, e.Error()
	}
	defer f.Close()
	if n, e := unix.IoctlRetInt(int(f.Fd()), 0xae00); e != nil || n != 12 {
		return cap, "KVM API version 12 required"
	}
	if _, e = os.Stat("/dev/net/tun"); e != nil {
		return cap, e.Error()
	}
	if _, e = exec.LookPath("ip"); e != nil {
		return cap, "iproute2 is required"
	}
	return cap, ""
}

// A jailer's uid transition can clear the parent-death signal. Match the
// executable's inode inside this locked VMAN directory before stopping an orphan.
func recoverJails(dir string) error {
	jails, _ := filepath.Glob(dir + "/jails/firecracker/vm-*")
	for _, jail := range jails {
		binary, e := os.Stat(jail + "/root/firecracker")
		if e == nil {
			procs, _ := filepath.Glob("/proc/[0-9]*/exe")
			for _, p := range procs {
				pid, _ := strconv.Atoi(strings.Split(p, "/")[2])
				fd, err := unix.PidfdOpen(pid, 0)
				if err != nil {
					continue
				}
				info, err := os.Stat(p)
				if err == nil && os.SameFile(info, binary) {
					err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
					if err == nil {
						var n int
						n, err = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 3000)
						if n == 0 && err == nil {
							err = unix.ETIMEDOUT
						}
					}
					if err != nil {
						unix.Close(fd)
						return fmt.Errorf("stop orphan: %w", err)
					}
				}
				unix.Close(fd)
			}
		}
		if e = os.RemoveAll(jail); e != nil {
			return e
		}
	}
	files, _ := filepath.Glob(dir + "/tmp/upload-*")
	for _, name := range files {
		if st, e := os.Stat(name); e == nil && time.Since(st.ModTime()) > time.Minute {
			os.Remove(name)
		}
	}
	return nil
}

// Reflinks keep snapshots cheap on Btrfs and XFS. The fallback preserves
// holes in disks on other filesystems without interpreting guest metadata.
func reflink(out, in *os.File) bool { return unix.IoctlFileClone(int(out.Fd()), int(in.Fd())) == nil }
func copyDisk(out *diskWriter, in *os.File) error {
	st, err := in.Stat()
	if err != nil {
		return err
	}
	var pos int64
	for pos < st.Size() {
		start, e := unix.Seek(int(in.Fd()), pos, unix.SEEK_DATA)
		if e == unix.ENXIO {
			break
		}
		if e == unix.EINVAL {
			_, err := io.Copy(out, io.NewSectionReader(in, 0, st.Size()))
			return err
		}
		if e != nil {
			return e
		}
		end, e := unix.Seek(int(in.Fd()), start, unix.SEEK_HOLE)
		if e != nil {
			return e
		}
		if _, e = out.file.Seek(start, io.SeekStart); e != nil {
			return e
		}
		if _, e = io.CopyN(out, io.NewSectionReader(in, start, end-start), end-start); e != nil {
			return e
		}
		pos = end
	}
	return out.file.Truncate(st.Size())
}

func (d *serverDiagnostics) inspectHost() {
	var info unix.Sysinfo_t
	if unix.Sysinfo(&info) == nil {
		d.HostUptime = int64(info.Uptime)
	}
	var name unix.Utsname
	if unix.Uname(&name) == nil {
		d.Kernel = unix.ByteSliceToString(name.Release[:])
	}
	var fs unix.Statfs_t
	if unix.Statfs(d.Storage, &fs) == nil {
		switch fs.Type {
		case unix.EXT4_SUPER_MAGIC:
			d.Filesystem = "ext4"
		case unix.XFS_SUPER_MAGIC:
			d.Filesystem = "XFS"
		default:
			d.Filesystem = "Other (thin disks only)"
		}
	}
}
