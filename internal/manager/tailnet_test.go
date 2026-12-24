package manager

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"vman/internal/microvm"
	"vman/internal/providers"
	"vman/internal/seed"
)

type reportingGuest struct {
	microvm.Instance
	report seed.Report
}

func (m *reportingGuest) Done() <-chan struct{}        { return nil }
func (m *reportingGuest) Stop() error                  { return nil }
func (m *reportingGuest) Report() (seed.Report, error) { return m.report, nil }

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func TestTailnetNames(t *testing.T) {
	for _, tc := range []struct {
		scenario, want string
	}{
		{"normal", "buildbox"},
		{"collision", "buildbox-2"},
		{"custom", "custom"},
		{"wrong tag", ""},
		{"foreign device", ""},
		{"wrong address", ""},
		{"wrong node", ""},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			s := testManager(t)
			v := VM{ID: "vm-123456abcdef", Name: "buildbox", Account: liveOwner, Runtime: Runtime{Phase: "running"}}
			p := &plan{Node: "n1234", Provisioned: true}
			g := &reportingGuest{report: seed.Report{Node: p.Node, IP: "100.77.1.1"}}
			s.VMs = []VM{v}
			s.live.Plans[v.ID] = p
			s.live.running[v.ID] = g
			s.live.Profiles[v.Account] = &profile{Client: "client", Secret: "secret", Tag: "tag:vman"}
			original := nodeName(v.Name, v.ID)
			label, deletes, writes := original, 0, 0
			if tc.scenario == "custom" {
				label = "custom"
			}
			old := providers.Client
			defer func() { providers.Client = old }()
			providers.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				code, data := 200, "{}"
				switch r.Method + " " + r.URL.Path {
				case "POST /api/v2/oauth/token":
					data = `{"access_token":"auth"}`
				case "GET /api/v2/device/n1234":
					d := providers.Device{NodeID: "n1234", Name: label + ".test.ts.net", Hostname: original, Addresses: []string{"100.77.1.1"}, Tags: []string{"tag:vman"}}
					switch tc.scenario {
					case "wrong tag":
						d.Tags = nil
					case "foreign device":
						d.Name = "buildbox.test.ts.net"
						d.Hostname = "buildbox"
					case "wrong address":
						d.Addresses = nil
					case "wrong node":
						d.NodeID = "n9999"
					}
					b, _ := json.Marshal(d)
					data = string(b)
				case "POST /api/v2/device/n1234/name":
					writes++
					if !p.NodeVerified {
						t.Fatal("rename before identity check")
					}
					var body struct{ Name string }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if tc.scenario == "collision" && body.Name == "buildbox" {
						code = 409
					} else {
						label = body.Name
					}
				case "GET /api/v2/tailnet/-/devices":
					data = `{"devices":[{"name":"buildbox.test.ts.net"},{"name":"buildbox-1.test.ts.net"}]}`
				case "DELETE /api/v2/device/n1234":
					deletes++
				default:
					t.Fatalf("unexpected provider call %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data))}, nil
			})}
			s.step(v.ID)
			if tc.want == "" {
				if p.NodeVerified || writes != 0 {
					t.Fatal("unverified node renamed")
				}
				r := providers.Removal{Node: p.Node, Hostname: original, Tag: "tag:vman", IP: g.report.IP}
				if r.Clean() == nil || deletes != 0 {
					t.Fatal("unverified cleanup")
				}
				return
			}
			if !p.NameSynced || label != tc.want || (tc.scenario == "custom" && writes != 0) {
				t.Fatalf("got %s with %d writes", label, writes)
			}
			g.report.Node = "n6666"
			s.step(v.ID)
			if p.Node != "n1234" {
				t.Fatal("guest replaced bound node")
			}
			label = "later-custom-name"
			s.VMs[0].Phase = "deleting"
			s.step(v.ID)
			r := s.live.Pending[v.ID]
			if !r.NodeVerified || r.Clean() != nil || deletes != 1 {
				t.Fatal("failed to clean renamed device")
			}
		})
	}
}
