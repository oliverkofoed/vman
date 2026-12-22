package seed

import (
	"bytes"
	"testing"
)

func TestNoCloud(t *testing.T) {
	c := Config{ID: "vm-abc", Name: "example", UserData: "#!/bin/sh\ntrue\n", Secret: "test-service-secret"}
	var b bytes.Buffer
	if e := c.WriteNoCloud(&b); e != nil {
		t.Fatal(e)
	}
	if !bytes.Contains(b.Bytes(), []byte("CIDATA")) || bytes.Contains(b.Bytes(), []byte(c.Secret)) {
		t.Fatal("incorrect drive contents")
	}
	_, user, e := c.ReadNoCloud(bytes.NewReader(b.Bytes()))
	if e != nil || user != c.UserData {
		t.Fatal(user, e)
	}
	c.ID = "vm-other"
	if _, _, e = c.ReadNoCloud(bytes.NewReader(b.Bytes())); e == nil {
		t.Fatal("wrong VM identity accepted")
	}
}
