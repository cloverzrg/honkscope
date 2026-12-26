package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"

	"github.com/cloverzrg/honkscope/internal/honk"
)

type Status struct {
	Kind, State, Message, Visibility, Epoch           string
	First, Attempt, Success, Records, Active, Seconds int64
	Truncated                                         bool
}

func (s *Store) Status(now int64) ([]Status, error) {
	var rows []Status
	if err := s.db.Raw("SELECT kind,state,message,visibility,epoch,first,attempt,success,records,active,truncated FROM jobs").Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]Status, 0, len(honk.Jobs))
	for _, j := range honk.Jobs {
		a := Status{Kind: j.Kind, State: "waiting"}
		for _, r := range rows {
			if r.Kind == j.Kind {
				a = r
				break
			}
		}
		a.Seconds = j.Seconds
		if a.State == "ok" && now-a.Success > j.Seconds*2+5 {
			a.State = "stale"
			a.Message = "未按期更新"
		}
		result = append(result, a)
	}
	return result, nil
}

type Incident struct {
	Kind, Message                             string
	Started, LastFailure, Failures, Recovered int64
}

func (s *Store) Incidents(ctx context.Context, now int64) ([]Incident, error) {
	events := []Incident{}
	err := s.db.WithContext(ctx).Raw(`SELECT kind,started,last_failure,failures,message,recovered
    FROM incidents WHERE recovered=0 OR recovered>=?
    ORDER BY (recovered=0) DESC, recovered DESC, last_failure DESC LIMIT 100`, now-SummaryTTL).Scan(&events).Error
	return events, err
}

func (s *Store) Failure(kind string, ts int64, cause error) error {
	state := "error"
	if errors.Is(cause, honk.ErrUnsupported) {
		state = "unsupported"
	}
	var failures int64
	err := s.transaction(func(tx *sql.Tx) error {
		result, err := tx.Exec(`INSERT INTO jobs(kind,attempt,state,message) VALUES (?,?,?,?)
      ON CONFLICT(kind) DO UPDATE SET attempt=excluded.attempt,state=excluded.state,message=excluded.message
      WHERE jobs.attempt<excluded.attempt`, kind, ts, state, cause.Error())
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed == 0 {
			return err
		}
		return tx.QueryRow(`INSERT INTO incidents(kind,started,last_failure,failures,message) VALUES(?,?,?,1,?)
      ON CONFLICT(kind) WHERE recovered=0 DO UPDATE SET last_failure=excluded.last_failure,
      failures=failures+1,message=excluded.message RETURNING failures`, kind, ts, ts, cause.Error()).Scan(&failures)
	})
	if err == nil && failures == 1 {
		log.Printf("%s 采集失败 原因=%q", kind, cause.Error())
	}
	return err
}

func (s *Store) Save(j honk.Job, observed int64, f honk.Frame) error {
	ts := observed / j.Seconds * j.Seconds
	var started, failures int64
	err := s.transaction(func(tx *sql.Tx) error {
		var last, attempt, active int64
		var state string
		var data []byte
		err := tx.QueryRow("SELECT success,attempt,state,snapshot FROM jobs WHERE kind=?", j.Kind).Scan(&last, &attempt, &state, &data)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if observed < attempt || observed <= last {
			return nil
		}
		count := len(f.Entries)
		if j.Kind != "usage" && ts <= last/j.Seconds*j.Seconds {
			return nil
		}
		switch j.Kind {
		case "active":
			// Gauges need no baseline. Keep the previous maximum so a live
			// minute can exclude the reading exactly at the query's right edge.
			if _, err = tx.Exec(`INSERT INTO active_connections(res,ts,peak,samples,latest)
			    VALUES(5,?, ?,1,?), (60,?, ?,1,?)
			    ON CONFLICT(res,ts) DO UPDATE SET prior_peak=peak, peak=MAX(peak,excluded.peak),
			    samples=samples+1, latest=excluded.latest`, ts, f.Active, ts, ts/60*60, f.Active, ts); err != nil {
				return err
			}
			active, count, data = f.Active, 1, nil
		case "usage":
			// Hourly snapshots can be refreshed within the same five-minute slot.
			count = 0
			for _, h := range f.Hours {
				if h.At < observed-SummaryTTL || h.At > observed {
					continue
				}
				if _, err = tx.Exec(`INSERT INTO hours VALUES (?,?,?,?) ON CONFLICT(ts) DO UPDATE SET d=excluded.d,u=excluded.u,n=excluded.n
       WHERE hours.d!=excluded.d OR hours.u!=excluded.u OR hours.n!=excluded.n`, h.At, h.Down, h.Up, h.Connections); err != nil {
					return err
				}
				count++
			}
			data = nil
		default:
			last = last / j.Seconds * j.Seconds
			if last > 0 && ts-last < SummaryTTL {
				var prev honk.Frame
				if err = json.Unmarshal(data, &prev); err != nil {
					return err
				}
				if err = ingest(tx, j, last, ts, prev, f); err != nil {
					return err
				}
			}
			for _, v := range f.Entries {
				active += v.Active
			}
			if data, err = json.Marshal(f); err != nil {
				return err
			}
		}
		if state == "error" || state == "unsupported" {
			err = tx.QueryRow(`UPDATE incidents SET recovered=? WHERE kind=? AND recovered=0
        RETURNING started,failures`, observed, j.Kind).Scan(&started, &failures)
			// A database upgraded during an outage may only have the job status.
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		_, err = tx.Exec(`INSERT INTO jobs(kind,first,success,attempt,records,state,message,truncated,visibility,epoch,snapshot,active)
    VALUES(?,?,?,?,?,'ok','',?,?,?,?,?)
    ON CONFLICT(kind) DO UPDATE SET first=CASE WHEN jobs.first=0 THEN excluded.first ELSE jobs.first END,
    success=excluded.success,attempt=excluded.attempt,records=excluded.records,state='ok',message='',
    truncated=excluded.truncated,visibility=excluded.visibility,epoch=excluded.epoch,snapshot=excluded.snapshot,active=excluded.active`,
			j.Kind, observed, observed, observed, count, f.Truncated, f.Visibility, f.Epoch, data, active)
		return err
	})
	if err == nil && failures > 0 {
		log.Printf("%s 采集恢复 失败次数=%d 持续=%ds", j.Kind, failures, observed-started)
	}
	return err
}

func plus(a, b honk.Values) honk.Values {
	return honk.Values{Down: a.Down + b.Down, Up: a.Up + b.Up, Connections: a.Connections + b.Connections, Errors: a.Errors + b.Errors}
}

func diff(cur, old honk.Entry) (honk.Values, bool) {
	partial := false
	sub := func(a, b int64, missing bool) int64 {
		if missing || a < b {
			partial = true
			return 0
		}
		return a - b
	}
	return honk.Values{
		Down:        sub(cur.Down, old.Down, cur.MissingDown || old.MissingDown),
		Up:          sub(cur.Up, old.Up, cur.MissingUp || old.MissingUp),
		Connections: sub(cur.Connections, old.Connections, false),
		Errors:      sub(cur.Errors, old.Errors, false),
	}, partial
}

func archive(tx *sql.Tx, ts int64, f honk.Frame) error {
	for _, e := range f.Entries {
		if _, err := tx.Exec("INSERT OR IGNORE INTO archive VALUES(?,?,?,?,?,?,?)", ts, f.Epoch, e.Out, e.Down, e.Up, e.Connections, e.Errors); err != nil {
			return err
		}
	}
	return nil
}

func ingest(tx *sql.Tx, j honk.Job, last, ts int64, prev, cur honk.Frame) error {
	if prev.Epoch != cur.Epoch {
		if j.Kind == "out" {
			return archive(tx, last, prev)
		}
		return nil // No subtraction across instances, counter epochs or rule generations.
	}
	gap := ts-last != j.Seconds
	partial := prev.Truncated || cur.Truncated
	totals := map[string]honk.Values{}
	changes := map[honk.Series]honk.Entry{}
	for key, v := range cur.Entries {
		old, seen := prev.Entries[key]
		if !seen {
			if j.Kind != "flows" || prev.Truncated || (v.Started != 0 && v.Started < last) {
				partial = true
				continue
			}
		}
		delta, bad := diff(v, old)
		partial = partial || bad
		if delta == (honk.Values{}) {
			continue
		}
		if gap {
			group := v.Out
			if j.Kind == "dns" {
				group = v.Label
			}
			totals[group] = plus(totals[group], delta)
			continue
		}
		v.Values = plus(changes[v.Series].Values, delta)
		changes[v.Series] = v
	}
	if gap {
		// Report the interval as a whole. Never assign it to a point on the chart.
		for out, v := range totals {
			if _, err := tx.Exec("INSERT INTO gaps VALUES(?,?,?,?,?,?,?,?)", last, ts, j.Kind, out, v.Down, v.Up, v.Connections, v.Errors); err != nil {
				return err
			}
		}
		return nil
	}
	resolutions := []int64{60}
	if j.Seconds == 5 {
		resolutions = append(resolutions, 5)
	}
	for _, res := range resolutions {
		if _, err := tx.Exec(`INSERT INTO pulse VALUES(?,?,?,1,?) ON CONFLICT DO UPDATE SET
      samples=samples+1,partial=partial+excluded.partial`, j.Kind, res, last/res*res, partial); err != nil {
			return err
		}
	}
	for k, v := range changes {
		args := []any{j.Kind, k.Out, k.Device, k.Target, k.Label, k.Version}
		var id, lastUsed int64
		minute := last / 60 * 60
		err := tx.QueryRow(`SELECT id,last_used FROM series WHERE kind=? AND outbound=? AND device=? AND target=? AND label=? AND version=?`, args...).Scan(&id, &lastUsed)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRow("INSERT INTO series(kind,outbound,device,target,label,version,last_used) VALUES(?,?,?,?,?,?,?) RETURNING id", append(args, minute)...).Scan(&id)
		} else if err == nil && minute > lastUsed {
			_, err = tx.Exec("UPDATE series SET last_used=? WHERE id=?", minute, id)
		}
		if err != nil {
			return err
		}
		for _, res := range resolutions {
			if _, err = tx.Exec(`INSERT INTO metric VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET
      d=d+excluded.d,u=u+excluded.u,n=n+excluded.n,e=e+excluded.e,ip=excluded.ip`,
				j.Kind, res, last/res*res, id, v.IP, v.Down, v.Up, v.Connections, v.Errors); err != nil {
				return err
			}
		}
	}
	return nil
}
