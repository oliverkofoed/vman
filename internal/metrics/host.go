package metrics

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

var Steps = [...]int64{15, 360, 2520, 10800}

const Retention = 30 * 86400

// Each metric keeps the breakdown from the instant of its host peak. Stacking
// unrelated per-VM peaks can exceed the physical machine's entire capacity.
type Point struct {
	Time     int64           `json:"t"`
	Total    float64         `json:"total"`
	Capacity float64         `json:"capacity"`
	Parts    json.RawMessage `json:"parts"`
}

type History map[string][3][]Point

func Save(db *sql.DB, now int64, sample [3]Point) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range Steps {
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

func ReadHistory(db *sql.DB) History {
	rows, err := db.Query("SELECT step,metric,t,total,capacity,parts FROM host_samples WHERE t>=? ORDER BY step,metric,t", time.Now().Unix()-Retention-10800)
	if err != nil {
		return nil
	}
	defer rows.Close()
	h := History{}
	for rows.Next() {
		var step, metric int
		var p Point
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
