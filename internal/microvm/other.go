//go:build !linux

package microvm

import "errors"

func Launch(Boot) (Instance, error) { return nil, errors.New("requires Linux KVM") }
