package store

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"gorm.io/gorm"
)

type Query struct {
	Expand                           string
	Filters                          Filters
	From, To                         int64
	Out, Device, Target, Sort        string
	DevicePage, TargetPage           int
	DeviceForDomain, DeviceForTarget string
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
type ActivePoint struct {
	At, Until, Samples, Active int64
}
type Coverage struct{ Samples, Partial int64 }
type Traffic struct {
	Window
	Total, Sample, Selected, Gap, Recent honk.Values
	OutStats, FlowStats                  Coverage
	RecentAt                             int64
	Trend, SelectedTrend                 []Point
	ActiveTrend                          []ActivePoint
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

// Share the traffic time axis, but never its filters, deltas or coverage.
func (r *Traffic) activeTrend(db *gorm.DB) error {
	var rows []ActivePoint
	// Only the live minute can extend to the exclusive end of the window.
	err := db.Raw(`SELECT (ts/?)*? AS 'at',
	    MAX(CASE WHEN latest>=? THEN prior_peak ELSE peak END) AS active,
	    SUM(samples-(latest>=?)) AS samples
	    FROM active_connections WHERE res=? AND ts>=? AND ts<? GROUP BY ts/?`,
		r.Step, r.Step, r.To, r.To, r.Resolution, r.From, r.To, r.Step).Scan(&rows).Error
	if err != nil {
		return err
	}
	r.ActiveTrend = make([]ActivePoint, len(r.Trend))
	for i, p := range r.Trend {
		r.ActiveTrend[i] = ActivePoint{At: p.At, Until: p.Until}
	}
	for _, row := range rows {
		p := &r.ActiveTrend[row.At/r.Step-r.From/r.Step]
		p.Active, p.Samples = row.Active, row.Samples
	}
	return nil
}

func coverage(db *gorm.DB, w Window, kind string) (Coverage, error) {
	var c Coverage
	err := db.Raw(`SELECT COALESCE(SUM(samples),0) samples,COALESCE(SUM(partial),0) partial
   FROM pulse WHERE kind=? AND res=? AND ts>=? AND ts<?`, kind, w.Resolution, w.From, w.To).Scan(&c).Error
	return c, err
}

const sum = `SUM(d) AS down,SUM(u) AS up,SUM(n) AS connections,SUM(e) AS errors`

// Use the same bound predicates in the out trend, latest reading and gap sum.
func (f Filters) outboundSQL() any {
	include, exclude := f.Include.Out, f.Exclude.Out
	switch {
	case len(include) > 0 && len(exclude) > 0:
		return gorm.Expr("outbound IN ? AND outbound NOT IN ?", include, exclude)
	case len(include) > 0:
		return gorm.Expr("outbound IN ?", include)
	case len(exclude) > 0:
		return gorm.Expr("outbound NOT IN ?", exclude)
	default:
		return gorm.Expr("1")
	}
}

func (s *Store) Traffic(ctx context.Context, now int64, q Query) (Traffic, error) {
	w := window(now, q, true)
	f := q.filters()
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
		r.Outbounds = slices.DeleteFunc(r.Outbounds, func(row Row) bool { return !f.outbound(row.Name) })
		for _, row := range r.Outbounds {
			r.Total = plus(r.Total, row.Values)
		}
		rank(r.Outbounds, q.Sort)
		var trend []Point
		// Aggregate pulses independently so multiple outbounds never inflate coverage.
		if err = db.Raw(`WITH data AS (
    SELECT ts,`+sum+` FROM metric m JOIN series s ON s.id=m.sid
    WHERE m.kind='out' AND res=? AND ts>=? AND ts<? AND ? GROUP BY ts
   ) SELECT (p.ts/?)*? AS 'at', SUM(samples) samples, SUM(partial) partial,
    SUM(IFNULL(down,0)) down, SUM(IFNULL(up,0)) up, SUM(IFNULL(connections,0)) connections, SUM(IFNULL(errors,0)) errors
    FROM pulse p LEFT JOIN data ON p.ts=data.ts
    WHERE p.kind='out' AND res=? AND p.ts>=? AND p.ts<? GROUP BY p.ts/?`,
			w.Resolution, w.From, w.To, f.outboundSQL(), w.Step, w.Step, w.Resolution, w.From, w.To, w.Step).Scan(&trend).Error; err != nil {
			return err
		}
		r.Trend = points(w, trend)
		if err = r.activeTrend(db); err != nil {
			return err
		}
		if w.Resolution == 5 {
			var recent Point
			if err = db.Raw(`SELECT p.ts+5 AS 'at',SUM(IFNULL(m.d,0)) down, SUM(IFNULL(m.u,0)) up
  FROM pulse p LEFT JOIN metric m ON m.kind='out' AND m.res=5 AND m.ts=p.ts
    AND m.sid IN (SELECT id FROM series WHERE kind='out' AND ?)
  WHERE p.kind='out' AND p.res=5 AND p.ts>=? AND p.ts<? GROUP BY p.ts ORDER BY p.ts DESC LIMIT 1`,
				f.outboundSQL(), max(w.From, w.To-15), w.To).Scan(&recent).Error; err != nil {
				return err
			}
			r.RecentAt = recent.At
			r.Recent = recent.Values
		}
		if err = db.Raw(`SELECT `+sum+` FROM gaps WHERE kind='out' AND start>=? AND end<=? AND ?`, w.From, w.To, f.outboundSQL()).Scan(&r.Gap).Error; err != nil {
			return err
		}
		if err = r.rankings(db, q, f); err != nil {
			return err
		}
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
	outSQL := any(gorm.Expr("1"))
	if kind == "rules" {
		outSQL = q.filters().outboundSQL()
	}
	err = db.Raw(`SELECT s.label name,s.version version,s.outbound AS 'out',s.target id,`+sum+` FROM metric m JOIN series s ON s.id=m.sid
   WHERE m.kind=? AND res=60 AND ts>=? AND ts<? AND ? GROUP BY m.sid ORDER BY connections DESC,s.label`,
		kind, w.From, w.To, outSQL).Scan(&r.Rows).Error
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

func hourly(db *gorm.DB, from int64) ([]Period, error) {
	rows := []Period{}
	err := db.Raw(`SELECT ts AS 'at',d down,u up,n connections,1 hours FROM hours WHERE ts>=? ORDER BY ts DESC`, from).Scan(&rows).Error
	return rows, err
}

func daily(hours []Period, loc *time.Location) []Period {
	days := []Period{}
	for _, p := range hours {
		t := time.Unix(p.At, 0).In(loc)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).Unix()
		if len(days) == 0 || days[len(days)-1].At != day {
			days = append(days, Period{At: day})
		}
		cur := &days[len(days)-1]
		cur.Values = plus(cur.Values, p.Values)
		cur.Hours++
	}
	return days
}

func (s *Store) History(ctx context.Context, now int64, loc *time.Location) (History, error) {
	db := s.db.WithContext(ctx)
	h := History{Archives: []Archive{}, Gaps: []Archive{}}
	from := now - SummaryTTL
	var err error
	h.Hourly, err = hourly(db, from)
	if err != nil {
		return h, err
	}
	h.Daily = daily(h.Hourly, loc)
	if err := db.Raw(`SELECT ts AS 'at',epoch,outbound AS 'out',d down,u up,n connections,e errors FROM archive WHERE ts>=? ORDER BY ts DESC,d DESC`, from).Scan(&h.Archives).Error; err != nil {
		return h, err
	}
	err = db.Raw(`SELECT end AS 'at',start,kind,outbound AS 'out',d down,u up,n connections,e errors FROM gaps WHERE end>=? ORDER BY end DESC,d DESC LIMIT 500`, from).Scan(&h.Gaps).Error
	return h, err
}
