package manager

type Resources struct {
	CPU  int `json:"vcpus"`
	RAM  int `json:"ramGiB"`
	Disk int `json:"diskGiB"`
}

type Account struct {
	Role       string   `json:"role,omitempty"`
	Suspended  bool     `json:"suspended,omitempty"`
	MaxCPUMode string   `json:"maxCpuMode,omitempty"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Tail       string   `json:"tail"`
	Keys       []string `json:"keys"`
	Domains    []string `json:"domains"`
	Reserved   [3]bool  `json:"reserved"`
	Resources
}

type Runtime struct {
	Detached     bool   `json:"tailnetDetached,omitempty"`
	DiskBytes    int64  `json:"diskBytes,omitempty"`
	DiskReady    bool   `json:"diskReady,omitempty"`
	DiskPolicy   string `json:"diskPolicy,omitempty"`
	CopyMethod   string `json:"copyMethod,omitempty"`
	Restart      string `json:"restartPolicy,omitempty"`
	Attempts     int    `json:"restartAttempts,omitempty"`
	RetryAt      int64  `json:"retryAt,omitempty"`
	LastExit     string `json:"lastExit,omitempty"`
	Init         string `json:"initialization,omitempty"`
	GuestVersion int    `json:"guestVersion,omitempty"`
	KeyStatus    string `json:"keyStatus,omitempty"`
	Filesystem   string `json:"filesystem,omitempty"`

	CPUMode    string `json:"cpuMode"`
	PinnedCPUs string `json:"pinnedCpus,omitempty"`
	CPUSlots   int    `json:"cpuSlots,omitempty"`
	PrivateIP  string `json:"privateIp,omitempty"`
	Phase      string `json:"phase,omitempty"`
	Problem    string `json:"problem,omitempty"`
	HostKey    string `json:"hostKey,omitempty"`
}

type VM struct {
	Runtime
	SSHKeyFingerprint string `json:"sshKeyFingerprint,omitempty"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	Image             string `json:"image"`
	Account           string `json:"account"`
	IP                string `json:"ip"`
	Created           int64  `json:"created"`
	Started           int64  `json:"started"`
	Expires           int64  `json:"expires"`
	Resources
}

type Image struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	OS      string   `json:"os"`
	Version string   `json:"version"`
	Size    string   `json:"size"`
	Cached  bool     `json:"cached"`
	Owner   string   `json:"owner"`
	Source  string   `json:"source"`
	History []string `json:"history"`
}

type Target struct {
	VM   string `json:"vm"`
	Port int    `json:"port"`
}

type Route struct {
	ID      string   `json:"id"`
	Account string   `json:"account"`
	Host    string   `json:"host"`
	Path    string   `json:"path"`
	Targets []Target `json:"targets"`
}

type Event struct {
	Time    int64  `json:"time"`
	Account string `json:"account"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Ref     string `json:"ref"`
}

type Token struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Account string `json:"account"`
	Created int64  `json:"created"`
}

type State struct {
	DiskLimits DiskLimits     `json:"diskLimits"`
	Archive    []Archived     `json:"archive,omitempty"`
	Startup    *startupStatus `json:"startup,omitempty"`
	Agents     []Grant        `json:"agents"`
	Host       string         `json:"host"`
	Factor     int            `json:"factor"`
	Reserve    Resources      `json:"reserve"`
	Accounts   []Account      `json:"accounts"`
	VMs        []VM           `json:"vms"`
	Images     []Image        `json:"images"`
	Routes     []Route        `json:"routes"`
	Events     []Event        `json:"events"`
	Tokens     []Token        `json:"tokens"`
}

type Action struct {
	DiskLimits *DiskLimits `json:"diskLimits,omitempty"`
	KeyNames   []string    `json:"keyNames"`
	issuer     string
	source     string
	DiskPolicy string `json:"diskPolicy"`
	Restart    string `json:"restartPolicy"`
	UserData   string `json:"userData"`

	CPUMode      string `json:"cpuMode"`
	Enabled      *bool  `json:"enabled"`
	staged       string
	size         int64
	ClientID     string `json:"clientId"`
	Tag          string `json:"tag"`
	SHA          string `json:"sha256"`
	URL          string `json:"url"`
	upload       string
	SSHPublicKey string  `json:"sshPublicKey"`
	Grant        Grant   `json:"grant"`
	Op           string  `json:"op"`
	ID           string  `json:"id"`
	Actor        string  `json:"actor"`
	Name         string  `json:"name"`
	Value        string  `json:"value"`
	TTL          string  `json:"ttl"`
	Image        string  `json:"image"`
	Public       bool    `json:"public"`
	Factor       int     `json:"factor"`
	Person       Account `json:"person"`
	Route        Route   `json:"route"`
	Resources
}

func (q Action) idempotent() bool { return q.Op == "create" || q.Op == "resize" || q.Op == "clone" }
