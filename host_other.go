//go:build !linux

package main

import (
	"io"
	"os"
)

func inspect(string) (Resources, string) { return Resources{}, "serve requires Linux KVM" }
func recoverJails(string) error          { return nil }

func copyDisk(out *diskWriter, in *os.File) error { _, e := io.Copy(out, in); return e }

func reflink(out, in *os.File) bool { return false }

type hostProbe struct{ diskCapacity int }

func (*hostProbe) read(string, []string) [3]hostPoint { return [3]hostPoint{} }

func (d *serverDiagnostics) inspectHost() {}
