package seed

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

func Revision(keys []string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(keys, "\n"))))
}
func MachineID(id string) string { return Revision([]string{"machine", id})[:32] }

// Config travels on a private read-only virtio drive, never on a kernel command line.
type Config struct {
	NoCloud, DetachTailnet    bool
	UserData                  string
	ID, Name, Secret, AuthKey string
	Keys                      []string
}
type Report struct {
	Version                                   int
	Init, KeyRevision, Filesystem             string
	IP, Node, HostKey, Error                  string
	CPU, Busy, RAM, Disk, RX, TX, Read, Write uint64
}
