package manager

import (
	"net/netip"

	"vman/internal/microvm"
	"vman/internal/providers"
)

// Called with the manager locked and the VM's lifecycle job active.
// Drop the lock for provider calls and reload plan pointers afterwards.
func (s *Manager) syncNodeName(v VM) error {
	p := s.live.Plans[v.ID]
	a := *s.profile(v.Account)
	node, verified := p.Node, p.NodeVerified
	expected := nodeName(v.Name, v.ID)
	s.Unlock()
	access, err := providers.Token(a.Client, a.Secret)
	var d providers.Device
	if err == nil {
		d, err = providers.LookupNode(access, node, expected, a.Tag, v.IP, verified)
	}
	s.Lock()
	if err != nil {
		return err
	}
	p = s.live.Plans[v.ID]
	if !verified {
		// Commit before the rename so a crash cannot strand the device.
		p.NodeVerified = true
		s.checkpoint()
	}
	// Preserve names already customized by a tailnet administrator.
	if s.find(v.ID).Phase != "running" {
		return nil
	}
	if d.Label() == expected {
		s.Unlock()
		err = providers.SetNodeName(access, node, v.Name)
		s.Lock()
		if err != nil {
			return err
		}
	}
	s.live.Plans[v.ID].NameSynced = true
	s.checkpoint()
	return nil
}

func nodeName(name, id string) string { return name[:min(46, len(name))] + "-" + id }

func (s *Manager) resolver(account string) microvm.Resolve {
	return func(host string) (netip.Addr, microvm.Instance) {
		s.Lock()
		defer s.Unlock()
		for _, v := range s.VMs {
			if v.Account == account && (v.Name+".vman" == host || v.PrivateIP == host) && v.Phase == "running" {
				ip, _ := netip.ParseAddr(v.PrivateIP)
				return ip, s.live.running[v.ID]
			}
		}
		return netip.Addr{}, nil
	}
}
