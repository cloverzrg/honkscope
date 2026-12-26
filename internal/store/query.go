package store

import (
	"context"
	"sort"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"gorm.io/gorm"
)

type Query struct {
	From, To                  int64
	Out, Device, Target, Sort string
	DevicePage, TargetPage    int
}
type Window struct{ From, To, Resolution, Step int64 }

func window(now int64, q Query, fine bool) Window {
	res := int64(60)
	if fine && q.From/5*5 >= now-DetailTTL && q.To-q.From <= 7200 {
		res = 5
	}
	from := max(q.From/res*res, (now-SummaryTTL+res-1)/res*res)
	to := min((q.To+res-1)/res*res, now/5*5)
	step := res
	switch span := to - from; {
	case span > 8*86400:
		step = 43200
	case span > 2*86400:
		step = 3600
	case span > 7200:
		step = 900
	case span > 600:
		step = 60
	}
	return Window{from, to, res, step}
}

type Row struct {
	honk.Values                `gorm:"embedded"`
	Name, IP, Out, Version, ID string
}
type Point struct {
	honk.Values                 `gorm:"embedded"`
	At, Until, Samples, Partial int64
}
type Coverage struct{ Samples, Partial int64 }
type Traffic struct {
	Window
	Total, Sample, Selected, Gap, Recent honk.Values
	OutStats, FlowStats                  Coverage
	RecentAt                             int64
	Trend                                []Point
	Outbounds, Devices, Targets          []Row
	DeviceCount, TargetCount             int
	DevicePage, TargetPage               int
	Comparable                           bool
}

func rank(rows []Row, order string) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if order == "up" && a.Up != b.Up {
			return a.Up > b.Up
		}
		if a.Down != b.Down {
			return a.Down > b.Down
		}
		if a.Up != b.Up {
			return a.Up > b.Up
		}
		return a.Name < b.Name
	})
}

func points(w Window, rows []Point) []Point {
	result := []Point{}
	for t := w.From; t < w.To; {
		until := min((t/w.Step+1)*w.Step, w.To)
		result = append(result, Point{At: t, Until: until})
		t = until
	}
	for _, p := range rows {
		index := p.At/w.Step - w.From/w.Step
		if index < 0 || index >= int64(len(result)) {
			continue
		}
		p.At = result[index].At
		p.Until = result[index].Until
		result[index] = p
	}
	return result
}
func coverage(db *gorm.DB, w Window, kind string) (Coverage, error) {
	var c Coverage
	err := db.Raw(`SELECT COALESCE(SUM(samples),0) samples,COALESCE(SUM(partial),0) partial
   FROM pulse WHERE kind=? AND res=? AND ts>=? AND ts<?`, kind, w.Resolution, w.From, w.To).Scan(&c).Error
	return c, err
}

const sum = `SUM(d) AS down,SUM(u) AS up,SUM(n) AS connections,SUM(e) AS errors`

func (s *Store) Traffic(ctx context.Context, now int64, q Query) (Traffic, error) {
	w := window(now, q, true)
	r := Traffic{Window: w, Outbounds: []Row{}}
	db := s.db.WithContext(ctx)
	err := db.Transaction(func(db *gorm.DB) error {
		var err error
		if r.OutStats, err = coverage(db, w, "out"); err != nil {
			return err
		}
		if r.FlowStats, err = coverage(db, w, "flows"); err != nil {
			return err
		}
		if err = db.Raw(`SELECT s.outbound name,`+sum+` FROM metric m JOIN series s ON s.id=m.sid
   WHERE m.kind='out' AND res=? AND ts>=? AND ts<? GROUP BY s.outbound`, w.Resolution, w.From, w.To).Scan(&r.Outbounds).Error; err != nil {
			return err
		}
		for _, row := range r.Outbounds {
			if q.Out == "" || row.Name == q.Out {
				r.Total = plus(r.Total, row.Values)
			}
		}
		rank(r.Outbounds, q.Sort)
		var trend []Point
		// Aggregate pulses independently so multiple outbounds never inflate coverage.
		if err = db.Raw(`WITH data AS (
    SELECT ts,`+sum+` FROM metric m JOIN series s ON s.id=m.sid
    WHERE m.kind='out' AND res=? AND ts>=? AND ts<? AND (?='' OR s.outbound=?) GROUP BY ts
   ) SELECT (p.ts/?)*? AS 'at', SUM(samples) samples, SUM(partial) partial,
    SUM(IFNULL(down,0)) down, SUM(IFNULL(up,0)) up, SUM(IFNULL(connections,0)) connections, SUM(IFNULL(errors,0)) errors
    FROM pulse p LEFT JOIN data ON p.ts=data.ts
    WHERE p.kind='out' AND res=? AND p.ts>=? AND p.ts<? GROUP BY p.ts/?`,
			w.Resolution, w.From, w.To, q.Out, q.Out, w.Step, w.Step, w.Resolution, w.From, w.To, w.Step).Scan(&trend).Error; err != nil {
			return err
		}
		r.Trend = points(w, trend)
		var recent Point
		if err = db.Raw(`SELECT p.ts+5 AS 'at',SUM(IFNULL(m.d,0)) down, SUM(IFNULL(m.u,0)) up
  FROM pulse p LEFT JOIN metric m ON m.kind='out' AND m.res=5 AND m.ts=p.ts
    AND (?='' OR m.sid IN (SELECT id FROM series WHERE kind='out' AND outbound=?))
  WHERE p.kind='out' AND p.res=5 AND p.ts>=? AND p.ts<? GROUP BY p.ts ORDER BY p.ts DESC LIMIT 1`,
			q.Out, q.Out, max(w.From, w.To-15), w.To).Scan(&recent).Error; err != nil {
			return err
		}
		r.RecentAt = recent.At
		r.Recent = recent.Values
		if err = db.Raw(`SELECT `+sum+` FROM gaps WHERE kind='out' AND start>=? AND end<=? AND (?='' OR outbound=?)`, w.From, w.To, q.Out, q.Out).Scan(&r.Gap).Error; err != nil {
			return err
		}
		// Collapse repeated buckets before doing dimension lookups for long queries.
		rows, err := db.Raw(`SELECT outbound,device,target,ip,down,up FROM
  (SELECT sid,ip,SUM(d) down,SUM(u) up,MAX(ts) latest FROM metric
   WHERE kind='flows' AND res=? AND ts>=? AND ts<? GROUP BY sid) agg
   JOIN series s ON s.id=agg.sid WHERE (?='' OR s.outbound=?) ORDER BY latest`,
			w.Resolution, w.From, w.To, q.Out, q.Out).Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		devices, targets := map[string]Row{}, map[string]Row{}
		for rows.Next() {
			var out, dev, target, ip string
			var v honk.Values
			if err = rows.Scan(&out, &dev, &target, &ip, &v.Down, &v.Up); err != nil {
				return err
			}
			r.Sample = plus(r.Sample, v)
			matchDevice := q.Device == "" || q.Device == dev
			matchTarget := q.Target == "" || q.Target == target
			if matchDevice && matchTarget {
				r.Selected = plus(r.Selected, v)
			}
			if matchTarget {
				devices[dev] = Row{Name: dev, IP: ip, Values: plus(devices[dev].Values, v)}
			}
			if matchDevice {
				targets[target] = Row{Name: target, Values: plus(targets[target].Values, v)}
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		r.Devices, r.DevicePage = ranked(devices, q.Sort, q.DevicePage)
		r.Targets, r.TargetPage = ranked(targets, q.Sort, q.TargetPage)
		r.DeviceCount = len(devices)
		r.TargetCount = len(targets)
		expected := (w.To - w.From) / 5
		r.Comparable = expected > 0 && r.OutStats.Samples == expected && r.FlowStats.Samples == expected &&
			r.OutStats.Partial+r.FlowStats.Partial == 0 && r.Total.Down >= r.Sample.Down && r.Total.Up >= r.Sample.Up
		return nil
	})
	return r, err
}

func ranked(m map[string]Row, order string, page int) ([]Row, int) {
	rows := make([]Row, 0, len(m))
	for _, v := range m {
		rows = append(rows, v)
	}
	rank(rows, order)
	const pageSize = 100
	page = min(max(0, page), max(0, (len(rows)-1)/pageSize))
	start := page * pageSize
	return rows[start:min(start+pageSize, len(rows))], page
}

type Breakdown struct {
	Window
	Coverage
	Rows []Row
}

func (s *Store) Breakdown(ctx context.Context, now int64, q Query, kind string) (Breakdown, error) {
	w := window(now, q, false)
	db := s.db.WithContext(ctx)
	info, err := coverage(db, w, kind)
	if err != nil {
		return Breakdown{}, err
	}
	r := Breakdown{Window: w, Coverage: info, Rows: []Row{}}
	if kind == "dns" {
		q.Out = ""
	}
	err = db.Raw(`SELECT s.label name,s.version version,s.outbound AS 'out',s.target id,`+sum+` FROM metric m JOIN series s ON s.id=m.sid
   WHERE m.kind=? AND res=60 AND ts>=? AND ts<? AND (?='' OR s.outbound=?) GROUP BY m.sid ORDER BY connections DESC,s.label`,
		kind, w.From, w.To, q.Out, q.Out).Scan(&r.Rows).Error
	if kind == "rules" {
		rank(r.Rows, q.Sort)
	}
	return r, err
}

type Period struct {
	honk.Values `gorm:"embedded"`
	At          int64
	Hours       int
}
type Archive struct {
	honk.Values      `gorm:"embedded"`
	At, Start        int64
	Epoch, Out, Kind string
}
type History struct {
	Hourly, Daily  []Period
	Archives, Gaps []Archive
}

func (s *Store) History(ctx context.Context, now int64, loc *time.Location) (History, error) {
	db := s.db.WithContext(ctx)
	h := History{Hourly: []Period{}, Daily: []Period{}, Archives: []Archive{}, Gaps: []Archive{}}
	from := now - SummaryTTL
	if err := db.Raw(`SELECT ts AS 'at',d down,u up,n connections,1 hours FROM hours WHERE ts>=? ORDER BY ts DESC`, from).Scan(&h.Hourly).Error; err != nil {
		return h, err
	}
	for _, p := range h.Hourly {
		t := time.Unix(p.At, 0).In(loc)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).Unix()
		if len(h.Daily) == 0 || h.Daily[len(h.Daily)-1].At != day {
			h.Daily = append(h.Daily, Period{At: day})
		}
		cur := &h.Daily[len(h.Daily)-1]
		cur.Values = plus(cur.Values, p.Values)
		cur.Hours++
	}
	if err := db.Raw(`SELECT ts AS 'at',epoch,outbound AS 'out',d down,u up,n connections,e errors FROM archive WHERE ts>=? ORDER BY ts DESC,d DESC`, from).Scan(&h.Archives).Error; err != nil {
		return h, err
	}
	err := db.Raw(`SELECT end AS 'at',start,kind,outbound AS 'out',d down,u up,n connections,e errors FROM gaps WHERE end>=? ORDER BY end DESC,d DESC LIMIT 500`, from).Scan(&h.Gaps).Error
	return h, err
}
