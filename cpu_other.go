//go:build !linux

package main

import "errors"

func hostCPUs() (cpuTopology, error) {
	return cpuTopology{}, errors.New("VM CPU affinity requires Linux")
}
