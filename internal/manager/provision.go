package manager

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"vman/internal/identity"
	"vman/internal/providers"
)

func publicKey(k string) (string, error) {
	k = strings.TrimSpace(k)
	pub, _, opts, rest, e := ssh.ParseAuthorizedKey([]byte(k))
	if e != nil || len(opts) > 0 || len(rest) > 0 || strings.ContainsAny(k, "\r\n") {
		return "", errors.New("use a single OpenSSH public key without options")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))), nil
}

func (s *Manager) applyLiveAction(q Action) (any, error) {
	q.Name = strings.TrimSpace(q.Name)
	if q.Actor == "" || q.Op == "reset" {
		return nil, errors.New("denied")
	}
	l := s.live
	p := s.profile(q.Actor)
	if s.suspended(q.Actor) {
		return nil, errors.New("account suspended")
	}
	if q.Op == "clone" {
		if err := s.prepareClone(&q); err != nil {
			return nil, err
		}
	}
	switch q.Op {
	case "cache", "update", "remove-image", "import", "snapshot":
		return s.imageAction(q)
	case "account":
		if q.Person.ID != "" {
			for _, a := range s.Accounts {
				if a.ID == q.Person.ID && !strings.EqualFold(q.Person.Email, a.Email) {
					return nil, errors.New("an existing login cannot be reassigned")
				}
			}
		}
	case "device":
		v := s.find(q.ID)
		if v == nil || v.Account != q.Actor || q.Enabled == nil || !s.stopped(v) || v.GuestVersion < 2 || p.Client == "" {
			return nil, errors.New("stop a v2 guest in your account to manage its tailnet device")
		}
		vmPlan := l.Plans[v.ID]
		if *q.Enabled {
			if _, pending := l.Pending["device-"+v.ID]; pending {
				return nil, errors.New("waiting for Tailscale to confirm removal")
			}
			v.Detached = false
			s.record("Tailnet enrollment enabled", v.Name, v.Account, v.ID)
		} else {
			if vmPlan.Node != "" {
				l.Pending["device-"+v.ID] = providers.Removal{Node: vmPlan.Node, NodeVerified: vmPlan.NodeVerified, IP: v.IP, Client: p.Client, Secret: p.Secret, Hostname: nodeName(v.Name, v.ID), Tag: p.Tag}
			}
			vmPlan.Node = ""
			vmPlan.NodeVerified = false
			vmPlan.NameSynced = false
			v.IP = ""
			v.Detached = true
			s.record("Tailnet removal requested", v.Name, v.Account, v.ID)
		}
		return *v, nil
	case "key":
		k, e := publicKey(q.SSHPublicKey)
		if e != nil {
			return nil, e
		}
		if len(p.Keys) >= 64 {
			return nil, errors.New("too many public keys")
		}
		if _, e = s.applyAction(q); e != nil {
			return nil, e
		}
		p.Keys[q.Name] = k
		return nil, nil
	case "remove-key":
		key := p.Keys[q.Name]
		s.withdrawKey(q.Actor, q.Name, key)
		delete(p.Keys, q.Name)
	case "tail":
		for _, v := range s.VMs {
			if v.Account == q.Actor {
				return nil, errors.New("delete this account's VMs before changing tailnets")
			}
		}
		if q.Name != "" {
			if !identity.Domain(q.Name) || !strings.HasPrefix(q.Tag, "tag:") || !identity.Hostname.MatchString(strings.TrimPrefix(q.Tag, "tag:")) || q.ClientID == "" || q.Value == "" {
				return nil, errors.New("provide a tailnet domain, OAuth credentials and a tag")
			}
			if _, e := providers.Token(q.ClientID, q.Value); e != nil {
				return nil, e
			}
		}
		p.Client = q.ClientID
		p.Secret = q.Value
		p.Tag = q.Tag
	case "domain", "remove-domain", "publish", "unpublish":
		return s.routeAction(q)
	case "create":
		if l.unavailable != "" {
			return nil, errors.New(l.unavailable)
		}
		if q.Disk < 4 || q.Disk > 8192 || int64(q.Disk)<<30 > s.diskBudget(q.Actor) {
			return nil, errors.New("insufficient account disk capacity")
		}
		if err := q.checkOptions(); err != nil {
			return nil, err
		}
		if q.UserData != "" && q.source == "" && l.Assets[q.Image].GuestVersion < 2 {
			return nil, errors.New("update the catalog image to enable cloud-init")
		}
		if err := s.checkProvision(q.Disk, q.Image, q.DiskPolicy, q.source); err != nil {
			return nil, err
		}
		if q.source == "" && l.Assets[q.Image].Bytes > int64(q.Disk)<<30 {
			return nil, errors.New("disk must fit the image")
		}
		keys := []string{}
		grants := []keyGrant{}
		for name, k := range p.Keys {
			if q.KeyNames != nil && !slices.Contains(q.KeyNames, name) {
				continue
			}
			keys = append(keys, k)
			grants = append(grants, keyGrant{Key: k, Name: name})
		}
		if q.SSHPublicKey != "" {
			k, e := publicKey(q.SSHPublicKey)
			if e != nil {
				return nil, e
			}
			keys = append(keys, k)
			grants = append(grants, keyGrant{Key: k, Issuer: q.issuer})
		}
		if len(keys) == 0 {
			return nil, errors.New("add an SSH public key in Settings or supply sshPublicKey")
		}
		result, e := s.applyAction(q)
		if e != nil {
			return nil, e
		}
		v := result.(VM)
		for n := 1; n < 65535; n++ {
			ip := fmt.Sprintf("10.77.%d.%d", n/256, n%256)
			if !slices.ContainsFunc(s.VMs, func(other VM) bool { return other.Account == q.Actor && other.PrivateIP == ip }) {
				v.PrivateIP = ip
				break
			}
		}
		if v.PrivateIP == "" {
			return nil, errors.New("private network exhausted")
		}
		s.find(v.ID).PrivateIP = v.PrivateIP
		l.Plans[v.ID] = &plan{UID: 200000 + s.next, Keys: keys, KeyGrants: grants, UserData: q.UserData, Source: q.source}
		return v, nil
	}
	return s.applyAction(q)
}
