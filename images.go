package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"vman/internal/microvm"
)

type asset struct {
	GuestVersion                       int
	ID, Name, OS, Version, URL, SHA256 string
	Bytes                              int64
}

var shaPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func (s *Manager) catalog() error {
	b, e := os.ReadFile(s.live.dir + "/catalog/images.json")
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var assets []asset
	if e = json.Unmarshal(b, &assets); e != nil {
		return e
	}
	for _, a := range assets {
		if !hostname.MatchString(a.ID) || !shaPattern.MatchString(a.SHA256) || a.Version == "" || a.Bytes < 1024 || a.Bytes > 32<<30 {
			return errors.New("invalid catalog manifest")
		}
		if _, ok := s.live.Assets[a.ID]; ok {
			continue
		}
		s.live.Assets[a.ID] = a
		s.Images = append(s.Images, Image{a.ID, a.Name, a.OS, a.Version, fmt.Sprintf("%d MiB", a.Bytes>>20), false, "", "Catalog", nil})
	}
	return nil
}
func (s *Manager) imagePath(id string) string { return s.live.dir + "/images/" + id + ".ext4" }
func (s *Manager) disk(id string) string      { return s.live.dir + "/disks/" + id + ".ext4" }
func publicDownload(raw string) (io.ReadCloser, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return nil, errors.New("use a public HTTPS image URL on port 443")
	}
	client := http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		h, p, _ := net.SplitHostPort(addr)
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", h)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if microvm.Public(ip) {
				return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", netip.AddrPortFrom(ip, 443).String())
			}
		}
		return nil, fmt.Errorf("no public address on port %s", p)
	}}}
	res, e := client.Get(raw)
	if e != nil {
		return nil, errors.New("image download failed")
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("image download returned HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}
func materialize(path string, src io.Reader, sha string, limit, headroom int64) (int64, error) {
	f, e := os.CreateTemp(filepath.Dir(path), ".incoming-")
	if e != nil {
		return 0, e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	r := bufio.NewReader(src)
	prefix, _ := r.Peek(2)
	var data io.Reader = r
	if string(prefix) == "\x1f\x8b" {
		z, e := gzip.NewReader(r)
		if e != nil {
			return 0, e
		}
		defer z.Close()
		data = z
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(&diskWriter{file: f, headroom: headroom}, h), io.LimitReader(data, limit+1))
	if e != nil {
		return 0, e
	}
	if n > limit {
		return 0, errors.New("image exceeds size or disk limit")
	}
	if sha != "" && fmt.Sprintf("%x", h.Sum(nil)) != sha {
		return 0, errors.New("uncompressed SHA-256 mismatch")
	}
	var sig [2]byte
	if _, e = f.ReadAt(sig[:], 1080); e != nil || sig != [2]byte{0x53, 0xef} || n%512 != 0 {
		return 0, errors.New("expected a raw ext4 filesystem")
	}
	if e = f.Sync(); e != nil {
		return 0, e
	}
	if e = f.Close(); e != nil {
		return 0, e
	}
	if e = checkHeadroom(filepath.Dir(path), headroom); e != nil {
		return 0, e
	}
	return n, os.Rename(f.Name(), path)
}
func (s *Manager) download(a asset, headroom int64) (int64, error) {
	var r io.ReadCloser
	var err error
	if filepath.Base(a.URL) == a.URL && a.URL != "." && a.URL != ".." {
		r, err = os.Open(s.live.dir + "/catalog/" + a.URL)
	} else {
		r, err = publicDownload(a.URL)
	}
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return materialize(s.imagePath(a.ID), r, a.SHA256, a.Bytes, headroom)
}

// Called under the manager lock. Release it during transfers and share a
// single in-flight download between concurrent VM launches.
func (s *Manager) cache(id string, update bool) error {
	ix := slices.IndexFunc(s.Images, func(m Image) bool { return m.ID == id })
	if ix < 0 {
		return errors.New("image unavailable")
	}
	m := &s.Images[ix]
	if _, err := os.Stat(s.imagePath(id)); err != nil {
		m.Cached = false
	}
	if !update && m.Cached {
		return nil
	}
	if m.Source != "Catalog" {
		return errors.New("only catalog images can be downloaded")
	}
	a := s.live.Assets[id]
	if update {
		data, e := os.ReadFile(s.live.dir + "/catalog/images.json")
		if e != nil {
			return e
		}
		var latest []asset
		if e = json.Unmarshal(data, &latest); e != nil {
			return e
		}
		for _, x := range latest {
			if x.ID == id {
				a = x
			}
		}
		if a.SHA256 == s.live.Assets[id].SHA256 && m.Cached {
			return nil
		}
	}
	if !shaPattern.MatchString(a.SHA256) || a.Bytes < 1024 || a.Bytes > 32<<30 {
		return errors.New("invalid catalog digest or size")
	}
	if wait := s.live.downloads[id]; wait != nil {
		s.Unlock()
		<-wait
		s.Lock()
		return s.cache(id, update)
	}
	if err := s.checkSpace(a.Bytes, id); err != nil {
		return err
	}
	s.live.transfers += a.Bytes
	defer func() { s.live.transfers -= a.Bytes }()
	done := make(chan struct{})
	s.live.downloads[id] = done
	headroom := s.diskFloor()
	s.Unlock()
	n, err := s.download(a, headroom)
	s.Lock()
	delete(s.live.downloads, id)
	close(done)
	if err != nil {
		return err
	}
	ix = slices.IndexFunc(s.Images, func(m Image) bool { return m.ID == id })
	if ix < 0 {
		return errors.New("image removed")
	}
	m = &s.Images[ix]
	if m.Version != a.Version {
		m.History = append([]string{m.Version}, m.History...)
	}
	a.Bytes = n
	m.Cached = true
	m.Version = a.Version
	m.Size = fmt.Sprintf("%d MiB", n>>20)
	s.live.Assets[id] = a
	s.record("Image cached", m.Name, liveOwner, id)
	return nil
}
func (s *Manager) imageAction(q Action) (any, error) {
	if q.Op == "cache" || q.Op == "update" {
		if q.Op == "update" && !s.isAdmin(q.Actor) {
			return nil, errors.New("server admin required")
		}
		return nil, s.cache(q.ID, q.Op == "update")
	}
	if q.Op == "remove-image" {
		if s.live.downloads[q.ID] != nil {
			return nil, errors.New("image download in progress")
		}
		for _, v := range s.VMs {
			if v.Image == q.ID && !s.live.Plans[v.ID].Provisioned {
				return nil, errors.New("pending VM needs this image")
			}
		}
		_, e := s.applyAction(q)
		if e != nil {
			return nil, e
		}
		if !slices.ContainsFunc(s.Images, func(m Image) bool { return m.ID == q.ID }) {
			delete(s.live.Assets, q.ID)
		}
		return nil, remove(s.imagePath(q.ID))
	}
	if q.Name == "" || len(q.Name) > 80 {
		return nil, errors.New("choose an image name")
	}
	source := "Import"
	if q.Op == "snapshot" {
		source = "VM snapshot"
	}
	if q.staged == "" {
		return nil, errors.New("image not staged")
	}
	id := makeID()
	own := q.Actor
	if q.Public && s.isAdmin(q.Actor) {
		own = ""
	}
	n := q.size
	meta := asset{ID: id, Bytes: n, SHA256: q.SHA}
	if q.Op == "snapshot" {
		meta.GuestVersion = s.find(q.ID).GuestVersion
	}
	s.live.Assets[id] = meta
	s.Images = append(s.Images, Image{id, q.Name, "Custom", "1", fmt.Sprintf("%d MiB", n>>20), true, own, source, nil})
	if e := s.capacity(s.Accounts, s.VMs, s.Reserve, s.Factor); e != nil {
		return nil, e
	}
	if e := os.Rename(q.staged, s.imagePath(id)); e != nil {
		return nil, e
	}
	s.record("Image added", q.Name, q.Actor, id)
	return id, nil
}

func (s *Manager) stage(q *Action) error {
	if !s.acquireTransfer() {
		return errors.New("other image transfers are in progress")
	}
	defer func() { <-s.live.uploads }()
	remaining := s.diskBudget(q.Actor)
	var r io.ReadCloser
	var err error
	if q.Op == "snapshot" {
		v := s.find(q.ID)
		if v == nil || v.Account != q.Actor || !s.stopped(v) || q.Public {
			return errors.New("snapshots require a stopped VM and private visibility")
		}
		if err := s.checkSpace(int64(v.Disk)<<30, ""); err != nil {
			return err
		}
		remaining = int64(v.Disk) << 30
		s.live.busy[v.ID] = true
		defer delete(s.live.busy, v.ID)
		r, err = os.Open(s.disk(v.ID))
	} else if !shaPattern.MatchString(q.SHA) {
		return errors.New("enter the uncompressed SHA-256")
	}
	if q.Op != "snapshot" {
		free, e := s.allocatableSpace("")
		if e != nil {
			return e
		}
		remaining = min(remaining, free, 32<<30)
		if remaining <= 0 {
			return errors.New("insufficient free disk for staging")
		}
	}
	headroom := s.diskFloor()
	s.live.transfers += remaining
	defer func() { s.live.transfers -= remaining }()
	s.Unlock()
	defer s.Lock()
	if q.Op != "snapshot" {
		if q.upload != "" {
			r, err = os.Open(q.upload)
		} else {
			r, err = publicDownload(q.URL)
		}
	}
	if err != nil {
		return err
	}
	defer r.Close()
	q.staged = s.live.dir + "/tmp/upload-" + makeID()
	limit := min(remaining, 32<<30)
	if q.Op == "snapshot" {
		limit = remaining
	}
	q.size, err = materialize(q.staged, r, q.SHA, limit, headroom)
	return err
}
func (s *Manager) acquireTransfer() bool {
	select {
	case s.live.uploads <- struct{}{}:
		return true
	default:
		return false
	}
}
func (s *Manager) diskBudget(account string) int64 {
	var free int64
	for _, a := range s.Accounts {
		if a.ID == account {
			free = int64(a.Disk) << 30
		}
	}
	for _, v := range s.VMs {
		if v.Account == account {
			free -= int64(v.Disk) << 30
		}
	}
	for _, m := range s.Images {
		if m.Owner == account || m.Source != "Catalog" && m.Owner == "" && account == liveOwner {
			free -= s.live.Assets[m.ID].Bytes
		}
	}
	return max(free, 0)
}
func remove(path string) error {
	e := os.Remove(path)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}
func makeDisk(src, dest string, size int64, policy string, allowSharing bool, headroom int64) (string, error) {
	in, e := os.Open(src)
	if e != nil {
		return "", e
	}
	defer in.Close()
	st, e := in.Stat()
	if e != nil {
		return "", e
	}
	if st.Size() > size {
		return "", errors.New("source exceeds target disk")
	}
	dir := filepath.Dir(dest)
	need := size
	if policy == "thin" {
		need = st.Size()
	}
	if err := checkHeadroom(dir, headroom+need); err != nil {
		return "", err
	}
	f, e := os.CreateTemp(dir, ".disk-")
	if e != nil {
		return "", e
	}
	defer f.Close()
	defer os.Remove(f.Name())
	method := "copy"
	if policy == "guaranteed" {
		// A regular buffered copy prevents shared extents from being introduced
		// by copy_file_range. Allocate the remaining space before committing.
		if e = preallocate(f, size); e != nil {
			return "", e
		}
		if _, e = io.Copy(struct{ io.Writer }{f}, struct{ io.Reader }{in}); e != nil {
			return "", e
		}
	} else if policy == "thin" {
		if allowSharing && reflink(f, in) {
			method = "reflink"
		} else if e = copyDisk(&diskWriter{file: f, headroom: headroom}, in); e != nil {
			return "", e
		}
	} else {
		return "", errors.New("unknown disk policy")
	}
	if e = f.Truncate(size); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	d, e := os.Open(dir)
	if e != nil {
		return "", e
	}
	defer d.Close()
	if err := checkHeadroom(dir, headroom); err != nil {
		return "", err
	}
	if e = os.Rename(f.Name(), dest); e != nil {
		return "", e
	}
	return method, d.Sync()
}
