package manager

import (
	"context"
	"fmt"
	"log"
	"time"

	"vman/internal/metrics"
	"vman/internal/seed"
)

type sample struct {
	at     time.Time
	report seed.Report
}

func (s *Manager) measure(v VM, r seed.Report) {
	now := time.Now()
	l := s.live
	old := l.last[v.ID]
	l.last[v.ID] = sample{now, r}
	var values [7]float64
	delta := func(a, b uint64) float64 {
		if a < b || old.at.IsZero() {
			return 0
		}
		return float64(a-b) / now.Sub(old.at).Seconds() / 1e6
	}
	p := old.report
	if p.CPU > 0 && r.CPU > p.CPU && r.Busy >= p.Busy {
		values[0] = min(100, 100*float64(r.Busy-p.Busy)/float64(r.CPU-p.CPU))
	}
	values[1] = min(100, 100*float64(r.RAM)/float64(v.RAM<<30))
	values[2] = min(100, 100*float64(r.Disk)/float64(v.Disk<<30))
	values[3] = delta(r.RX, p.RX) * 8
	values[4] = delta(r.TX, p.TX) * 8
	values[5] = delta(r.Read, p.Read)
	values[6] = delta(r.Write, p.Write)
	tx, e := l.db.Begin()
	if e != nil {
		return
	}
	defer tx.Rollback()
	for _, step := range metrics.Steps {
		_, e = tx.Exec(`INSERT INTO samples VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(vm,step,t) DO UPDATE SET cpu=max(cpu,excluded.cpu),ram=max(ram,excluded.ram),disk=max(disk,excluded.disk),rx=max(rx,excluded.rx),tx=max(tx,excluded.tx),rd=max(rd,excluded.rd),wr=max(wr,excluded.wr),cores=max(cores,excluded.cores),memory=max(memory,excluded.memory),used=max(used,excluded.used)`, v.ID, now.Unix()/step*step, step, values[0], values[1], values[2], values[3], values[4], values[5], values[6], values[0]*float64(v.CPU)/100, values[1]*float64(v.RAM)/100, values[2]*float64(v.Disk)/100)
		if e != nil {
			return
		}
		if _, e = tx.Exec("DELETE FROM samples WHERE vm=? AND step=? AND t<?", v.ID, step, now.Unix()-step*241); e != nil {
			return
		}
	}
	tx.Commit()
}

func (s *Manager) history(vms []VM) map[string]map[string][][11]float64 {
	h := map[string]map[string][][11]float64{}
	for _, v := range vms {
		m := map[string][][11]float64{}
		h[v.ID] = m
		rows, e := s.live.db.Query("SELECT step,t,cpu,ram,disk,rx,tx,rd,wr,cores,memory,used FROM samples WHERE vm=? ORDER BY step,t", v.ID)
		if e != nil {
			continue
		}
		for rows.Next() {
			var p [11]float64
			var step int
			if rows.Scan(&step, &p[0], &p[1], &p[2], &p[3], &p[4], &p[5], &p[6], &p[7], &p[8], &p[9], &p[10]) == nil {
				key := fmt.Sprint(step)
				m[key] = append(m[key], p)
			}
		}
		rows.Close()
	}
	return h
}

// Sample even on an empty server. Keep procfs and filesystem I/O off the
// controller lock and let the runtime keep serving guests independently.
func (s *Manager) monitorHost(ctx context.Context) {
	var probe metrics.Probe
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		s.Lock()
		ids := make([]string, 0, len(s.VMs))
		for _, v := range s.VMs {
			ids = append(ids, v.ID)
		}
		s.Unlock()
		points := probe.Read(s.live.dir, ids)
		// The startup estimate includes free space and allocated VM blocks.
		// Recover that budget after cleanup without restarting the controller.
		// Only raise it when no staging operations can distort the sample.
		s.Lock()
		if probe.DiskCapacity > s.live.capacity.Disk && s.pendingBytes("") == 0 {
			s.live.capacity.Disk = probe.DiskCapacity
		}
		s.Unlock()
		if err := metrics.Save(s.live.db, time.Now().Unix(), points); err != nil {
			log.Printf("record host usage: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
