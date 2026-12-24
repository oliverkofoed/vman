package manager

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
)

func installBundle(dir string) error {
	for _, name := range []string{"cloudflared", "firecracker", "jailer", "vmlinux"} {
		src, err := web.Open("static/runtime/" + name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		defer src.Close()
		dst := dir + "/bin/" + name
		tmp, err := os.CreateTemp(dir+"/bin", ".runtime-")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		h := sha256.New()
		_, err = io.Copy(io.MultiWriter(tmp, h), src)
		if err == nil {
			err = tmp.Chmod(0755)
		}
		if err == nil {
			err = tmp.Sync()
		}
		tmp.Close()
		if err != nil {
			return err
		}
		if err = os.Rename(tmp.Name(), dst); err != nil {
			return err
		}
		if err = os.WriteFile(dst+".sha256", []byte(fmt.Sprintf("%x\n", h.Sum(nil))), 0600); err != nil {
			return err
		}
	}
	return nil
}
