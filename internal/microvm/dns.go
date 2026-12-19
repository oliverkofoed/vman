package microvm

import (
	"golang.org/x/net/dns/dnsmessage"
	"strings"
)

func dnsReply(packet []byte, lookup Resolve) []byte {
	var msg dnsmessage.Message
	if msg.Unpack(packet) != nil || msg.Response || len(msg.Questions) != 1 {
		return nil
	}
	q := msg.Questions[0]
	host := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
	if !strings.HasSuffix(host, ".vman") {
		return nil
	}
	msg.Response = true
	msg.Authoritative = true
	msg.RecursionAvailable = true
	msg.Answers = nil
	msg.Additionals = nil
	msg.Authorities = nil
	ip, _ := lookup(host)
	if !ip.Is4() {
		msg.RCode = dnsmessage.RCodeNameError
	} else if q.Type == dnsmessage.TypeA {
		msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, Type: q.Type, TTL: 3}, Body: &dnsmessage.AResource{A: ip.As4()}}}
	}
	reply, _ := msg.Pack()
	return reply
}
