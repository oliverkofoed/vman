package seed

// Config travels on a private read-only virtio drive, never on a kernel command line.
type Config struct {
	ID, Name, Secret, AuthKey string
	Keys                      []string
}
type Report struct {
	IP, Node, HostKey, Error                  string
	CPU, Busy, RAM, Disk, RX, TX, Read, Write uint64
}
