package manager

import (
	"errors"
	"slices"
	"strings"

	"vman/internal/identity"
)

func (s *Manager) saveAccount(q Action) error {
	p := q.Person
	if p.Role != "" && p.Role != "member" && p.Role != "admin" {
		return errors.New("choose member or admin")
	}
	if p.Name == "" || !strings.Contains(p.Email, "@") {
		return errors.New("Enter a name and email")
	}
	list := slices.Clone(s.Accounts)
	for _, x := range list {
		if strings.EqualFold(x.Email, p.Email) && x.ID != p.ID {
			return errors.New("An account already uses this email")
		}
	}
	hadAdmin := false
	if p.ID == "" {
		p.ID = identity.NewID()
		list = append(list, p)
	} else {
		i := slices.IndexFunc(list, func(x Account) bool { return x.ID == p.ID })
		if i < 0 {
			return errMissing
		}
		hadAdmin = list[i].Role == "admin"
		if p.Role != "" {
			if s.isOwner(p.ID) || p.ID == q.Actor && p.Role != "admin" {
				return errors.New("you cannot change this account's role")
			}
			list[i].Role = p.Role
		}
		list[i].Name = p.Name
		list[i].Email = p.Email
		list[i].Resources = p.Resources
		list[i].Reserved = p.Reserved
		list[i].MaxCPUMode = p.MaxCPUMode
	}
	if err := s.capacity(list, s.VMs, s.Reserve, s.Factor); err != nil {
		return err
	}
	s.Accounts = list
	s.record("Account saved", p.Name, p.ID, "")
	if p.Role == "admin" && !hadAdmin {
		s.record("Granted server admin", p.Email, q.Actor, "")
	} else if p.Role == "member" && hadAdmin {
		s.record("Revoked server admin", p.Email, q.Actor, "")
	}
	return nil
}
