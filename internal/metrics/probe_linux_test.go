package metrics

import (
	"testing"
)

func TestLinuxHostUsage(t *testing.T) {
	total, busy, cores := cpuCounters("cpu  10 2 4 80 1 1 2 0 7 0\ncpu0 0\ncpu1 0\nintr 7\n")
	if total != 100 || busy != 19 || cores != 2 {
		t.Fatal(total, busy, cores)
	}
	used, capacity := memoryUsage("MemTotal: 8388608 kB\nMemFree: 524288 kB\nMemAvailable: 3145728 kB\n")
	if capacity != 8 || used != 5 {
		t.Fatal(used, capacity)
	}
	if _, capacity = memoryUsage("MemTotal: 8388608 kB\n"); capacity != 0 {
		t.Fatal("missing MemAvailable reported as full")
	}
}
