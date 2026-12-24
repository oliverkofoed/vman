//go:build !linux

package manager

func inspect(string) (Resources, string) { return Resources{}, "serve requires Linux KVM" }
func recoverJails(string) error          { return nil }

func (d *serverDiagnostics) inspectHost() {}
