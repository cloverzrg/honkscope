package store

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"gorm.io/gorm"
)

// Collapse each series before loading its dimensions. SQLite returns ip from
// the row containing MAX(ts); ascending order gives each device its latest IP.
func eachFlow(db *gorm.DB, w Window, f Filters, visit func(int64, pathKey, string, honk.Values)) error {
	rows, err := db.Raw(`SELECT sid,device,outbound,target,ip,down,up FROM
  (SELECT sid,ip,SUM(d) down,SUM(u) up,MAX(ts) latest FROM metric
   WHERE kind='flows' AND res=? AND ts>=? AND ts<? GROUP BY sid) agg
   JOIN series s ON s.id=agg.sid ORDER BY latest`, w.Resolution, w.From, w.To).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sid int64
		var k pathKey
		var ip string
		var v honk.Values
		if err := rows.Scan(&sid, &k.Device, &k.Out, &k.Target, &ip, &v.Down, &v.Up); err != nil {
			return err
		}
		if f.outbound(k.Out) {
			visit(sid, k, ip, v)
		}
	}
	return rows.Err()
}

// A single bound list avoids SQLite's limit on the number of parameters.
// Aggregate coverage separately so series count never multiplies a pulse.
func sampledPoints(db *gorm.DB, w Window, ids []int64) ([]Point, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var rows []Point
	err = db.Raw(`WITH data AS (
  SELECT ts/? bucket,SUM(d) down,SUM(u) up FROM metric
  WHERE kind='flows' AND res=? AND ts>=? AND ts<? AND sid IN (SELECT value FROM json_each(?)) GROUP BY ts/?
 ), coverage AS (
  SELECT ts/? bucket,SUM(samples) samples,SUM(partial) partial FROM pulse
  WHERE kind='flows' AND res=? AND ts>=? AND ts<? GROUP BY ts/?
 ) SELECT coverage.bucket*? AS 'at', samples, partial, IFNULL(down,0) down, IFNULL(up,0) up
 FROM coverage LEFT JOIN data USING(bucket) ORDER BY coverage.bucket`,
		w.Step, w.Resolution, w.From, w.To, string(encoded), w.Step, w.Step, w.Resolution, w.From, w.To, w.Step, w.Step).Scan(&rows).Error
	return rows, err
}

// Site selection narrows only the device list, after the shared filters.
func (q Query) deviceMatchesSite(target, display string) bool {
	if q.DeviceForDomain != "" {
		if !q.Filters.Group {
			display = mainDomain(target)
		}
		return display == q.DeviceForDomain
	}
	return q.DeviceForTarget == "" || target == q.DeviceForTarget
}

func (r *Traffic) rankings(db *gorm.DB, q Query, f Filters) error {
	devices, targets := map[string]Row{}, map[string]Row{}
	ids := []int64{}
	err := eachFlow(db, r.Window, f, func(sid int64, k pathKey, ip string, v honk.Values) {
		r.Sample = plus(r.Sample, v)
		name, dev, target := f.match(k)
		if dev && target {
			r.Selected = plus(r.Selected, v)
			if f.Active() {
				ids = append(ids, sid)
			}
		}
		// Single legacy drilldowns expose peers in the selected dimension.
		// The multi-select UI gets its alternatives separately from Options.
		if target && (dev || q.Device != "") && q.deviceMatchesSite(k.Target, name) {
			devices[k.Device] = Row{Name: k.Device, IP: ip, Values: plus(devices[k.Device].Values, v)}
		}
		if dev && (target || q.Target != "") {
			// Drill into the target list only. Do not change the selected traffic.
			if f.Group && q.Expand != "" {
				if name != q.Expand {
					return
				}
				name = k.Target
			}
			targets[name] = Row{Name: name, Values: plus(targets[name].Values, v)}
		}
	})
	if err != nil {
		return err
	}
	r.Devices, r.DevicePage = ranked(devices, q.Sort, q.DevicePage)
	r.Targets, r.TargetPage = ranked(targets, q.Sort, q.TargetPage)
	r.DeviceCount, r.TargetCount = len(devices), len(targets)
	if f.Active() {
		rows, err := sampledPoints(db, r.Window, ids)
		if err != nil {
			return err
		}
		r.SelectedTrend = points(r.Window, rows)
	}
	return nil
}

type Path struct {
	Device, Out, Target string
	Down, Up            int64
}
type FlowMap struct {
	Window
	FlowStats Coverage
	Selected  honk.Values
	Paths     []Path
	DeviceIPs map[string]string
}

func (s *Store) Paths(ctx context.Context, now int64, q Query, metric string) (FlowMap, error) {
	r := FlowMap{Window: window(now, q, true), DeviceIPs: map[string]string{}}
	ips := map[string]string{}
	f := q.filters()
	paths := map[pathKey]honk.Values{}
	err := s.db.WithContext(ctx).Transaction(func(db *gorm.DB) error {
		var err error
		r.FlowStats, err = coverage(db, r.Window, "flows")
		if err != nil {
			return err
		}
		return eachFlow(db, r.Window, f, func(_ int64, k pathKey, ip string, v honk.Values) {
			name, device, target := f.match(k)
			if !device || !target {
				return
			}
			ips[k.Device] = ip
			k.Target = name
			r.Selected = plus(r.Selected, v)
			paths[k] = plus(paths[k], v)
		})
	})
	if err != nil {
		return r, err
	}
	r.Paths = compactPaths(paths, metric)
	for _, path := range r.Paths {
		if ip := ips[path.Device]; ip != "" {
			r.DeviceIPs[path.Device] = ip
		}
	}
	return r, nil
}

// Bound all three dimensions independently. The empty name is reserved for
// the remainder (ingestion labels unknown values), never a filterable target.
func compactPaths(paths map[pathKey]honk.Values, metric string) []Path {
	const limit = 10
	weights := [3]map[string]int64{{}, {}, {}}
	for k, v := range paths {
		value := v.Down + v.Up
		if metric == "down" {
			value = v.Down
		}
		if metric == "up" {
			value = v.Up
		}
		for i, key := range []string{k.Device, k.Out, k.Target} {
			weights[i][key] += value
		}
	}
	for _, m := range weights {
		if len(m) <= limit {
			continue
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			if m[a] != m[b] {
				return m[a] > m[b]
			}
			return a < b
		})
		for _, k := range keys[limit:] {
			delete(m, k)
		}
	}
	merged := map[pathKey]honk.Values{}
	for k, v := range paths {
		for i, key := range []*string{&k.Device, &k.Out, &k.Target} {
			if _, ok := weights[i][*key]; !ok {
				*key = ""
			}
		}
		merged[k] = plus(merged[k], v)
	}
	result := make([]Path, 0, len(merged))
	for k, v := range merged {
		result = append(result, Path{k.Device, k.Out, k.Target, v.Down, v.Up})
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Device != b.Device {
			return a.Device < b.Device
		}
		if a.Out != b.Out {
			return a.Out < b.Out
		}
		return a.Target < b.Target
	})
	return result
}

type Day struct {
	At, Until                  int64
	Down, Up                   int64
	Samples, Expected, Partial int64
	Pending                    bool `json:",omitempty"`
}
type Calendar struct {
	Filtered bool
	Days     []Day
}

func (s *Store) Calendar(ctx context.Context, now int64, loc *time.Location, f Filters) (Calendar, error) {
	today := time.Unix(now, 0).In(loc)
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	c := Calendar{Filtered: f.Active(), Days: make([]Day, 90)}
	// Use local dates, including days of 23/25 hours. Pick the largest
	// sub-day bucket aligned to every midnight in this range.
	step := int64(3600)
	for i := range c.Days {
		at := midnight.AddDate(0, 0, i-89).Unix()
		next := midnight.AddDate(0, 0, i-88).Unix()
		until := min(next, now/5*5)
		if at%step != 0 {
			step = 60
		}
		expected := (until - at) / 5
		if !c.Filtered {
			// Count UTC hour starts within this local day, including the current hour.
			expected = min(next-1, now)/3600 - (at+3599)/3600 + 1
		}
		c.Days[i] = Day{At: at, Until: until, Expected: expected}
	}
	db := s.db.WithContext(ctx)
	if !c.Filtered {
		hours, err := hourly(db, c.Days[0].At)
		if err != nil {
			return c, err
		}
		// Only the current UTC hour can be pending. Earlier holes stay visible.
		current := now / 3600 * 3600
		if current >= midnight.Unix() && (len(hours) == 0 || hours[0].At < current) {
			c.Days[len(c.Days)-1].Pending = true
		}
		byDay := map[int64]Period{}
		for _, d := range daily(hours, loc) {
			byDay[d.At] = d
		}
		for i := range c.Days {
			d := &c.Days[i]
			p := byDay[d.At]
			d.Down, d.Up, d.Samples = p.Down, p.Up, int64(p.Hours)
		}
		return c, nil
	}
	w := Window{From: c.Days[0].At, To: now / 5 * 5, Resolution: 60, Step: step}
	err := db.Transaction(func(db *gorm.DB) error {
		ids, err := selectedIDs(db, w.From, f)
		if err != nil {
			return err
		}
		rows, err := sampledPoints(db, w, ids)
		if err != nil {
			return err
		}
		i := 0
		for _, p := range rows {
			for i+1 < len(c.Days) && p.At >= c.Days[i+1].At {
				i++
			}
			d := &c.Days[i]
			d.Down += p.Down
			d.Up += p.Up
			d.Samples += p.Samples
			d.Partial += p.Partial
		}
		return nil
	})
	return c, err
}

func selectedIDs(db *gorm.DB, from int64, f Filters) ([]int64, error) {
	rows, err := db.Raw("SELECT id, device, outbound, target FROM series WHERE kind='flows' AND last_used>=?", from).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		var k pathKey
		if err := rows.Scan(&id, &k.Device, &k.Out, &k.Target); err != nil {
			return nil, err
		}
		if !f.outbound(k.Out) {
			continue
		}
		_, dev, target := f.match(k)
		if dev && target {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}
