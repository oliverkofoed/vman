package manager

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func hostCPUs() (cpuTopology, error) {
	var allowed unix.CPUSet
	if err := unix.SchedGetaffinity(0, &allowed); err != nil {
		return cpuTopology{}, fmt.Errorf("read runtime CPU affinity: %w", err)
	}
	var ids []int
	for i := 0; len(ids) < allowed.Count(); i++ {
		if allowed.IsSet(i) {
			ids = append(ids, i)
		}
	}
	return readTopology("/sys/devices/system/cpu", ids), nil
}

func readTopology(root string, ids []int) cpuTopology {
	t := cpuTopology{Allowed: ids}
	for _, i := range ids {
		dir := filepath.Join(root, "cpu"+strconv.Itoa(i))
		raw, err := os.ReadFile(dir + "/topology/thread_siblings_list")
		if err != nil {
			continue
		}
		group, err := cpuList(string(raw))
		if err != nil || len(group) == 0 || group[0] != i {
			continue
		}
		complete := true
		for _, id := range group {
			if !slices.Contains(ids, id) {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		node := 0
		if nodes, _ := filepath.Glob(dir + "/node[0-9]*"); len(nodes) == 1 {
			node, _ = strconv.Atoi(strings.TrimPrefix(filepath.Base(nodes[0]), "node"))
		}
		t.Cores = append(t.Cores, cpuCore{node, group})
	}
	return t
}
