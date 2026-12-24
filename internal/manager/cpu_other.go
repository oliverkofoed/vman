//go:build !linux

package manager

import (
	"errors"
)

func hostCPUs() (cpuTopology, error) {
	return cpuTopology{}, errors.New("VM CPU affinity requires Linux")
}
