package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"time"
)

// Each metric keeps the breakdown from the instant of its host peak. Stacking
// unrelated per-VM peaks can exceed the physical machine's entire capacity.
type hostPoint struct {
	Time     int64           `json:"t"`
	Total    float64         `json:"total"`
	Capacity float64         `json:"capacity"`
	Parts    json.RawMessage `json:"parts"`
}

type hostHistory map[string][3][]hostPoint

func saveHostSample(db *sql.DB, now int64, sample [3]hostPoint) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range historySteps {
		tick := now / step * step
		for i, p := range sample {
			if p.Capacity <= 0 {
				continue
			}
			_, err = tx.Exec(`INSERT INTO host_samples(step,metric,t,total,capacity,parts) VALUES(?,?,?,?,?,?)
    ON CONFLICT(step,metric,t) DO UPDATE SET total=excluded.total,capacity=excluded.capacity,parts=excluded.parts
    WHERE excluded.total>=host_samples.total`, step, i, tick, p.Total, p.Capacity, []byte(p.Parts))
			if err != nil {
				return err
			}
			if _, err = tx.Exec("DELETE FROM host_samples WHERE step=? AND metric=? AND t<?", step, i, tick-240*step); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (l *production) hostHistory() hostHistory {
	rows, err := l.db.Query("SELECT step,metric,t,total,capacity,parts FROM host_samples WHERE t>=? ORDER BY step,metric,t", time.Now().Unix()-retention-10800)
	if err != nil {
		return nil
	}
	defer rows.Close()
	h := hostHistory{}
	for rows.Next() {
		var step, metric int
		var p hostPoint
		var raw []byte
		if rows.Scan(&step, &metric, &p.Time, &p.Total, &p.Capacity, &raw) != nil || metric < 0 || metric >= 3 || !json.Valid(raw) {
			continue
		}
		p.Parts = raw
		key := fmt.Sprint(step)
		series := h[key]
		series[metric] = append(series[metric], p)
		h[key] = series
	}
	return h
}

// Sample even on an empty server. Keep procfs and filesystem I/O off the
// controller lock and let the runtime keep serving guests independently.
func (s *Manager) monitorHost(ctx context.Context) {
	var probe hostProbe
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		s.Lock()
		ids := make([]string, 0, len(s.VMs))
		for _, v := range s.VMs {
			ids = append(ids, v.ID)
		}
		s.Unlock()
		points := probe.read(s.live.dir, ids)
		// The startup estimate includes free space and allocated VM blocks.
		// Recover that budget after cleanup without restarting the controller.
		// Only raise it when no staging operations can distort the sample.
		s.Lock()
		if probe.diskCapacity > s.live.capacity.Disk && s.pendingBytes("") == 0 {
			s.live.capacity.Disk = probe.diskCapacity
		}
		s.Unlock()
		if err := saveHostSample(s.live.db, time.Now().Unix(), points); err != nil {
			log.Printf("record host usage: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
