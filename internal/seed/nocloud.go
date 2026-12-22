package seed

import (
	"errors"
	"github.com/kdomanski/iso9660"
	"io"
	"strings"
)

func (c Config) metadata() string {
	return "instance-id: " + c.ID + "\nlocal-hostname: " + c.Name + "\n"
}

// Keep VMAN service credentials off the standard NoCloud drive.
func (c Config) WriteNoCloud(dst io.Writer) error {
	w, e := iso9660.NewWriter()
	if e != nil {
		return e
	}
	defer w.Cleanup()
	if e = w.AddFile(strings.NewReader(c.metadata()), "meta-data"); e != nil {
		return e
	}
	if e = w.AddFile(strings.NewReader(c.UserData), "user-data"); e != nil {
		return e
	}
	return w.WriteTo(dst, "CIDATA")
}

// The bundled kernel does not need an ISO driver. Copy just these two files
// into the stock NoCloud seed directory inside the guest.
func (c Config) ReadNoCloud(src io.ReaderAt) (meta, user string, err error) {
	disk, e := iso9660.OpenImage(src)
	if e != nil {
		return "", "", e
	}
	root, e := disk.RootDir()
	if e != nil {
		return "", "", e
	}
	files, e := root.GetChildren()
	if e != nil {
		return "", "", e
	}
	for _, f := range files {
		data, e := io.ReadAll(io.LimitReader(f.Reader(), 32769))
		if e != nil {
			return "", "", e
		}
		switch f.Name() {
		case "user-data":
			user = string(data)
		case "meta-data":
			meta = string(data)
		}
	}
	if meta != c.metadata() || user == "" || len(user) > 32768 {
		return "", "", errors.New("invalid NoCloud seed")
	}
	return meta, user, nil
}
