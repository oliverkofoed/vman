package manager

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"vman/internal/identity"
)

// createVM validates the shared account policy and records the requested VM.
// The lifecycle worker provisions its disk and starts the guest asynchronously.
func (s *Manager) createVM(q Action, a *Account, now int64) (any, error) {
	if err := q.checkOptions(); err != nil {
		return nil, err
	}
	if q.CPUMode == "" {
		q.CPUMode = a.defaultMode()
	}
	if err := a.permits(q.CPUMode); err != nil {
		return nil, err
	}
	if !identity.Hostname.MatchString(q.Name) {
		return nil, errors.New("Use a lowercase VM name with letters, digits and internal hyphens")
	}
	for _, v := range s.VMs {
		if v.Account == a.ID && v.Name == q.Name {
			return nil, errors.New("VM name already in use")
		}
	}
	img := slices.IndexFunc(s.Images, func(m Image) bool { return m.ID == q.Image && (m.Owner == "" || m.Owner == a.ID) })
	if img < 0 && q.source == "" {
		return nil, errors.New("Select an available image")
	}
	if q.CPU < 1 || q.CPU > 64 || q.RAM < 1 || q.RAM > 512 || q.Disk < 4 || q.Disk > 8192 {
		return nil, errors.New("Check VM sizing. Minimum disk is 4 GiB")
	}
	expiry := int64(0)
	if q.TTL != "" {
		d, err := time.ParseDuration(q.TTL)
		if err != nil || d < time.Second {
			return nil, errors.New("Invalid lifetime")
		}
		expiry = now + int64(d.Seconds())
	}
	fingerprint := ""
	if q.SSHPublicKey != "" {
		line := strings.TrimSpace(q.SSHPublicKey)
		pub, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || len(opts) > 0 || len(rest) > 0 || strings.ContainsAny(line, "\r\n") {
			return nil, errors.New("Provide a single OpenSSH public key without options")
		}

		fingerprint = ssh.FingerprintSHA256(pub)
	}
	v := VM{Runtime{}, fingerprint, "vm-" + strconv.Itoa(s.next), q.Name, q.Image, a.ID, fmt.Sprintf("100.82.%d.%d", 14+s.next/250, 1+s.next%250), now, now, expiry, q.Resources}
	v.CPUMode = q.CPUMode
	v.Restart = q.Restart
	v.DiskPolicy = q.DiskPolicy
	if q.UserData != "" {
		v.Init = "pending"
	}
	if err := s.place(&v); err != nil {
		return nil, err
	}
	if err := s.capacity(s.Accounts, append(slices.Clone(s.VMs), v), s.Reserve, s.Factor); err != nil {
		return nil, err
	}
	if s.live != nil {
		v.ID = "vm-" + identity.NewID()
		v.IP = ""
		v.Phase = "starting"
	} else if img >= 0 && !s.Images[img].Cached {
		s.Images[img].Cached = true
		s.record("Image cached", s.Images[img].Name, a.ID, "")
	}
	s.next++
	s.VMs = append([]VM{v}, s.VMs...)
	s.record("Created", v.Name, a.ID, v.ID)
	return v, nil
}
