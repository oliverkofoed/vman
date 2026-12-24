package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPartialSMT(t *testing.T) {
	root := t.TempDir()
	for id, group := range map[string]string{"0": "0,4", "1": "1,5", "5": "1,5"} {
		dir := filepath.Join(root, "cpu"+id)
		if e := os.MkdirAll(dir+"/topology", 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(dir+"/node2", 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(dir+"/topology/thread_siblings_list", []byte(group+"\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	host := readTopology(root, []int{0, 1, 5, 7})
	if len(host.Allowed) != 4 || len(host.Cores) != 1 || host.Cores[0].Node != 2 || host.Cores[0].Threads[0] != 1 {
		t.Fatalf("incomplete or unknown cores eligible for pinning: %+v", host)
	}
}
