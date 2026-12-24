package manager

import (
	"errors"
	"net/url"
	"strconv"
	"time"

	"vman/internal/metrics"
)

type Allocation struct {
	At int64 `json:"at"`
	Resources
}

func (s *Manager) trackSize(v VM) {
	if s.live == nil {
		return
	}
	p := s.live.Plans[v.ID]
	if p == nil {
		return
	}
	n := len(p.Allocations)
	if n == 0 {
		p.Allocations = []Allocation{{v.Created, v.Resources}}
	} else if p.Allocations[n-1].Resources != v.Resources {
		p.Allocations = append(p.Allocations, Allocation{time.Now().Unix(), v.Resources})
	}
}

type Archived struct {
	Allocations []Allocation `json:"allocations,omitempty"`
	ID          string       `json:"id"`
	Account     string       `json:"account"`
	Name        string       `json:"name"`
	Created     int64        `json:"created"`
	Deleted     int64        `json:"deleted"`
	Reason      string       `json:"reason"`
	Resources
}

func (s *Manager) archiveVM(v VM, reason string) {
	now := time.Now().Unix()
	s.trackSize(v)
	var alloc []Allocation
	if s.live != nil && s.live.Plans[v.ID] != nil {
		alloc = s.live.Plans[v.ID].Allocations
	}
	s.Archive = append(s.Archive, Archived{alloc, v.ID, v.Account, v.Name, v.Created, now, reason, v.Resources})
	s.purgeArchive(now)
}

func (s *Manager) purgeArchive(now int64) {
	s.Archive = filter(s.Archive, func(a Archived) bool { return a.Deleted > now-metrics.Retention })
}

func (s *Manager) migrateSamples() error {
	tx, e := s.live.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var version int
	if e = tx.QueryRow("PRAGMA user_version").Scan(&version); e != nil {
		return e
	}
	if version == 0 {
		for _, col := range []string{"cores", "memory", "used"} {
			if _, e = tx.Exec("ALTER TABLE samples ADD COLUMN " + col + " REAL NOT NULL DEFAULT 0"); e != nil {
				return e
			}
		}
		for _, v := range s.VMs {
			if _, e = tx.Exec("UPDATE samples SET cores=cpu*?/100.0,memory=ram*?/100.0,used=disk*?/100.0 WHERE vm=?", v.CPU, v.RAM, v.Disk, v.ID); e != nil {
				return e
			}
		}
		if _, e = tx.Exec("PRAGMA user_version=1"); e != nil {
			return e
		}
	}
	return tx.Commit()
}

// Returned only on history screens, in bounded pages scoped to the logged-in account.
func (s *Manager) archived(actor string, q url.Values) (any, error) {
	step, err := strconv.Atoi(q.Get("step"))
	if err != nil || step != 15 && step != 360 && step != 2520 && step != 10800 {
		return nil, errors.New("invalid history interval")
	}
	now := time.Now().Unix()
	after := now - int64(241*step)
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		return nil, errors.New("invalid offset")
	}
	list := []Archived{}
	data := map[string]map[string][][11]float64{}
	next := 0
	admin := s.isAdmin(actor)
	for i := len(s.Archive) - 1 - offset; i >= 0; i-- {
		a := s.Archive[i]
		if a.Deleted <= after || a.Deleted <= now-metrics.Retention || a.Account != actor && !admin || q.Get("account") != "" && q.Get("account") != a.Account || q.Get("id") != "" && a.ID != q.Get("id") {
			continue
		}
		if len(list) >= 64 {
			next = len(s.Archive) - 1 - i
			break
		}
		list = append(list, a)
		rows, e := s.live.db.Query("SELECT t,cpu,ram,disk,rx,tx,rd,wr,cores,memory,used FROM samples WHERE vm=? AND step=? AND t>=? ORDER BY t", a.ID, step, after)
		if e != nil {
			return nil, e
		}
		var points [][11]float64
		for rows.Next() {
			var p [11]float64
			if e = rows.Scan(&p[0], &p[1], &p[2], &p[3], &p[4], &p[5], &p[6], &p[7], &p[8], &p[9], &p[10]); e != nil {
				rows.Close()
				return nil, e
			}
			points = append(points, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		data[a.ID] = map[string][][11]float64{strconv.Itoa(step): points}
	}
	return object{"archive": list, "history": data, "next": next}, nil
}
