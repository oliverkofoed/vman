package microvm

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func cpuMask(cpus []int) (unix.CPUSet, error) {
	var set unix.CPUSet
	for _, id := range cpus {
		if id < 0 {
			return set, errors.New("negative CPU ID")
		}
		set.Set(id)
	}
	if len(cpus) == 0 || set.Count() != len(cpus) {
		return set, errors.New("invalid or empty CPU mask")
	}
	return set, nil
}

func setMask(tid int, set unix.CPUSet) error {
	if err := unix.SchedSetaffinity(tid, &set); err != nil {
		return err
	}
	var actual unix.CPUSet
	if err := unix.SchedGetaffinity(tid, &actual); err != nil {
		return err
	}
	if actual != set {
		return errors.New("host restricted the requested CPU mask")
	}
	return nil
}

// The jailer inherits the launching thread's mask across fork and exec. This
// keeps even the earliest Firecracker threads out of other guests' cores.
func startOnCPUs(cmd *exec.Cmd, cpus []int) error {
	if len(cpus) == 0 {
		return cmd.Start()
	}
	mask, err := cpuMask(cpus)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	var saved unix.CPUSet
	if err = unix.SchedGetaffinity(0, &saved); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	if err = setMask(0, mask); err == nil {
		err = cmd.Start()
	}
	if restore := setMask(0, saved); restore != nil {
		// Never put a restricted thread back into Go's worker pool.
		if err == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
		return fmt.Errorf("restore runtime CPU affinity: %w", restore)
	}
	runtime.UnlockOSThread()
	return err
}

// SetCPUs moves every thread in a pooled VM, including its I/O workers.
func (m *machine) SetCPUs(cpus []int) error {
	return m.affinity(cpus, nil, 0)
}

func (m *machine) affinity(cpus, pins []int, want int) error {
	mask, err := cpuMask(cpus)
	if err != nil {
		return err
	}
	dir := fmt.Sprintf("/proc/%d/task", m.cmd.Process.Pid)
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-m.done:
			return errors.New("Firecracker exited while assigning CPUs")
		default:
		}
		tasks, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		count := 0
		for _, task := range tasks {
			tid, err := strconv.Atoi(task.Name())
			if err != nil {
				return err
			}
			data, err := os.ReadFile(dir + "/" + task.Name() + "/comm")
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			target := mask
			if index, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "fc_vcpu "); ok {
				count++
				if len(pins) > 0 {
					n, err := strconv.Atoi(index)
					if err != nil || n < 0 || n >= len(pins) || !mask.IsSet(pins[n]) {
						return errors.New("unexpected Firecracker vCPU mapping")
					}
					target.Zero()
					target.Set(pins[n])
				}
			}
			if err = setMask(tid, target); err != nil {
				if errors.Is(err, unix.ESRCH) {
					continue
				}
				return fmt.Errorf("set Firecracker thread %d affinity: %w", tid, err)
			}
		}
		if count >= want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("found %d of %d Firecracker vCPU threads", count, want)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
