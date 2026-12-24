package manager

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vman/internal/metrics"
)

func TestHostPeaksAndVisibility(t *testing.T) {
	s := testManager(t)
	now := time.Now().Unix() / 15 * 15
	save := func(at int64, cpu float64, parts string) {
		t.Helper()
		points := [3]metrics.Point{{Total: cpu, Capacity: 16, Parts: json.RawMessage(parts)}, {Total: 10 - cpu, Capacity: 32, Parts: json.RawMessage(parts)}}
		if err := metrics.Save(s.live.db, at, points); err != nil {
			t.Fatal(err)
		}
	}
	save(now-10815, 2, `{}`)
	save(now, 6, `{"vm-a":2}`)
	save(now+1, 4, `{"vm-b":3}`)
	series := metrics.ReadHistory(s.live.db)
	for _, step := range []string{"15", "360", "2520", "10800"} {
		rows := series[step]
		if step == "15" && len(rows[0]) != 1 {
			t.Fatal("short range retained expired host samples")
		}
		if len(rows[0]) == 0 || len(rows[1]) == 0 || len(rows[2]) != 0 {
			t.Fatalf("missing or invented measurements for %s", step)
		}
		cpu := rows[0][len(rows[0])-1]
		mem := rows[1][len(rows[1])-1]
		if cpu.Total != 6 || string(cpu.Parts) != `{"vm-a":2}` || mem.Total != 6 || string(mem.Parts) != `{"vm-b":3}` {
			t.Fatalf("host peak lost corresponding VM breakdown: %+v", rows)
		}
	}
	s.Accounts = append(s.Accounts, Account{ID: "viewer"}, Account{ID: "staff", Role: "admin"})
	for _, id := range []string{"viewer", liveOwner, "staff"} {
		b, err := json.Marshal(s.view(id))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"hostHistory"`) != (id != "viewer") {
			t.Errorf("wrong host visibility for %s", id)
		}
	}
}
