//go:build !linux

package metrics

type Probe struct{ DiskCapacity int }

func (*Probe) Read(string, []string) [3]Point { return [3]Point{} }
