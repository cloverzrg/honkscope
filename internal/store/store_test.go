package store

import (
	"bytes"
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
)

const base int64 = 1800000000

var out, flows, rules, dns, usage = honk.Jobs[0], honk.Jobs[1], honk.Jobs[2], honk.Jobs[3], honk.Jobs[4]
var active = honk.Jobs[5]

func openTest(t *testing.T, path string) *Store {
	t.Helper()
	if path == "" {
		path = filepath.Join(t.TempDir(), "test.db")
	}
	s, err := Open(path)
	must(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func frame(epoch string, down int64) honk.Frame {
	return honk.Frame{Epoch: epoch, Entries: map[string]honk.Entry{"Final": {Series: honk.Series{Out: "Final"}, Values: honk.Values{Down: down, Up: down / 2}}}}
}
func flow(down int64) honk.Frame {
	f := frame("abc", down)
	v := f.Entries["Final"]
	v.Device = "aa:bb"
	v.Target = "example.org"
	v.IP = "192.0.2.1"
	f.Entries["Final"] = v
	return f
}
func traffic(t *testing.T, s *Store, now, from, to int64) Traffic {
	t.Helper()
	r, err := s.Traffic(context.Background(), now, Query{From: from, To: to})
	must(t, err)
	return r
}

func TestTwelveSamplesRetention(t *testing.T) {
	s := openTest(t, "")
	for i := int64(0); i <= 12; i++ {
		must(t, s.Save(out, base+i*5, frame("a", 1000+i*10)))
		must(t, s.Save(flows, base+i*5, flow(100+i*8)))
	}
	r := traffic(t, s, base+60, base, base+60)
	if !r.Comparable || r.Total.Down != 120 || r.Sample.Down != 96 || len(r.Trend) != 12 || r.Trend[3].Down != 10 || r.Recent.Down != 10 || len(r.Devices) != 1 || r.Targets[0].Name != "example.org" {
		t.Fatalf("%+v", r)
	}
	must(t, s.Prune(base+DetailTTL+30))
	r = traffic(t, s, base+DetailTTL+30, base, base+60)
	if !r.Comparable || r.Resolution != 60 || r.Total.Down != 120 || r.Sample.Down != 96 || len(r.Trend) != 1 {
		t.Fatalf("%+v", r)
	}
	r = traffic(t, s, base+DetailTTL+30, base+30, base+60)
	if r.Resolution != 5 || r.Total.Down != 60 {
		t.Fatalf("%+v", r)
	}
	must(t, s.Prune(base+SummaryTTL+60))
	for _, table := range []string{"series", "metric", "pulse"} {
		var n int
		must(t, s.sql.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Errorf("%s retained %d", table, n)
		}
	}
}

func TestGapRestartAndEpoch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	s := openTest(t, path)
	must(t, s.Save(out, base, frame("old", 1000)))
	must(t, s.Close())
	s = openTest(t, path)
	must(t, s.Save(out, base+5, frame("old", 1010)))
	must(t, s.Save(out, base+5, frame("old", 1050)))
	must(t, s.Failure("out", base+10, errors.New("离线")))
	must(t, s.Save(out, base+30, frame("old", 1110)))
	must(t, s.Save(out, base+35, frame("new", 500)))
	must(t, s.Save(out, base+40, frame("new", 514)))
	r := traffic(t, s, base+40, base, base+40)
	if r.Total.Down != 24 || r.Gap.Down != 100 || r.Comparable || r.Trend[1].Samples != 0 || r.Trend[6].Samples != 0 {
		t.Fatalf("%+v", r)
	}
	h, err := s.History(t.Context(), base+40, time.UTC)
	must(t, err)
	if len(h.Archives) != 1 || h.Archives[0].Down != 1110 || len(h.Gaps) != 1 {
		t.Fatalf("%+v", h)
	}
}

func TestPartialFlowsAndFilters(t *testing.T) {
	s := openTest(t, "")
	must(t, s.Save(flows, base, flow(10)))
	f := flow(20)
	f.Entries["new"] = honk.Entry{Series: honk.Series{Device: "other", Target: "x", Out: "Final"}, Values: honk.Values{Down: 50}}
	must(t, s.Save(flows, base+5, f))
	r, err := s.Traffic(t.Context(), base+5, Query{From: base, To: base + 5, Device: "aa:bb", Out: "Final"})
	must(t, err)
	if r.Sample.Down != 60 || r.Selected.Down != 10 || len(r.Targets) != 1 || len(r.Devices) != 2 {
		t.Fatalf("%+v", r)
	}
	f = flow(22)
	f.Truncated = true
	must(t, s.Save(flows, base+10, f))
	f = flow(24)
	f.Entries["old"] = honk.Entry{Values: honk.Values{Down: 900}}
	must(t, s.Save(flows, base+15, f))
	f = flow(26)
	f.Epoch = "reboot"
	must(t, s.Save(flows, base+20, f))
	r = traffic(t, s, base+20, base, base+20)
	if r.Sample.Down != 64 || r.Comparable || r.FlowStats.Partial != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestHourUpsertAndLocalDay(t *testing.T) {
	s := openTest(t, "")
	a := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC).Unix()
	f := honk.Frame{Hours: []honk.Hour{{At: a, Values: honk.Values{Down: 10}}, {At: a + 3600, Values: honk.Values{Down: 20}}}}
	must(t, s.Save(usage, a+3600, f))
	f.Hours[1].Down = 30
	must(t, s.Save(usage, a+3900, f))
	h, err := s.History(t.Context(), a+3900, time.FixedZone("SGT", 8*3600))
	must(t, err)
	if len(h.Daily) != 2 || h.Daily[0].Down != 30 || h.Daily[1].Down != 10 {
		t.Fatalf("%+v", h)
	}
	must(t, s.Prune(a+SummaryTTL+3900))
	h, err = s.History(t.Context(), a+3900, time.UTC)
	must(t, err)
	if len(h.Hourly) != 0 {
		t.Fatal("expired hours remain")
	}
}

func TestIndependentJobs(t *testing.T) {
	s := openTest(t, "")
	for _, j := range []honk.Job{rules, dns} {
		for i, e := range []string{"a", "a", "b", "b"} {
			v := honk.Entry{Series: honk.Series{Label: "row", Version: e}, Values: honk.Values{Connections: int64(i) * 4}}
			must(t, s.Save(j, base+int64(i)*j.Seconds, honk.Frame{Epoch: e, Entries: map[string]honk.Entry{"x": v}}))
		}
		r, err := s.Breakdown(t.Context(), base+180, Query{From: base, To: base + 180}, j.Kind)
		must(t, err)
		if len(r.Rows) != 2 || r.Rows[0].Connections != 4 {
			t.Fatal(r)
		}
	}
	must(t, s.Failure("usage", base+180, honk.ErrUnsupported))
	stats, err := s.Status(base + 180)
	must(t, err)
	if len(stats) != len(honk.Jobs) || stats[4].State != "unsupported" || stats[3].State != "ok" {
		t.Fatal(stats)
	}
}

func TestActiveConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "active.db")
	s := openTest(t, path)
	save := func(offset, n int64) {
		t.Helper()
		must(t, s.Save(active, base+offset, honk.Frame{Active: n}))
	}
	save(0, 80)
	save(4, 1000) // Duplicate in the same slot.
	save(5, 260)
	must(t, s.Failure(active.Kind, base+10, honk.ErrUnsupported))
	must(t, s.Close())
	s = openTest(t, path)
	save(15, 0)
	save(10, 999) // Late response after recovery.
	save(55, 95)
	save(60, 120)
	must(t, s.Save(out, base, frame("x", 0)))
	must(t, s.Save(out, base+5, frame("x", 20)))
	r, err := s.Traffic(t.Context(), base+65, Query{From: base, To: base + 60, Out: "other", Device: "other"})
	must(t, err)
	if len(r.ActiveTrend) != 12 || r.Total.Connections != 0 || r.OutStats.Samples != 1 || r.FlowStats.Samples != 0 {
		t.Fatal(r)
	}
	for i, p := range r.ActiveTrend {
		n, ok := map[int]int64{0: 80, 1: 260, 3: 0, 11: 95}[i]
		if p.At != base+int64(i)*5 || p.Until != p.At+5 || (p.Samples == 1) != ok || p.Active != n {
			t.Fatalf("slot %d: %+v", i, p)
		}
	}
	// Aggregating the fine tier and querying the minute tier must agree.
	r = traffic(t, s, base+3600, base, base+3600)
	want := ActivePoint{At: base, Until: base + 60, Samples: 4, Active: 260}
	if r.Resolution != 5 || r.ActiveTrend[0] != want || r.ActiveTrend[1].Active != 120 || r.ActiveTrend[2].Samples != 0 {
		t.Fatal(r.ActiveTrend[:3])
	}
	must(t, s.Prune(base+DetailTTL+120))
	r = traffic(t, s, base+DetailTTL+120, base, base+120)
	if r.Resolution != 60 || r.ActiveTrend[0] != want || r.ActiveTrend[1].Samples != 1 {
		t.Fatal(r.ActiveTrend)
	}
	r = traffic(t, s, base+DetailTTL+120, base, base+86400)
	if p := r.ActiveTrend[0]; p.Active != 260 || p.Samples != 5 || p.Until != base+900 {
		t.Fatal(p)
	}
	for _, tc := range []struct{ now, want int64 }{{base + DetailTTL + 120, 2}, {base + SummaryTTL + 60, 1}, {base + SummaryTTL + 120, 0}} {
		must(t, s.Prune(tc.now))
		var count int64
		must(t, s.sql.QueryRow("SELECT COUNT(*) FROM active_connections").Scan(&count))
		if count != tc.want {
			t.Fatalf("retained %d rows, want %d", count, tc.want)
		}
	}
}

func TestActiveLiveMinuteAndRollback(t *testing.T) {
	s := openTest(t, "")
	must(t, s.Save(active, base, honk.Frame{Active: 0}))
	_, err := s.sql.Exec("CREATE TRIGGER fail_active BEFORE UPDATE ON jobs BEGIN SELECT RAISE(ABORT,'test failure'); END")
	must(t, err)
	if s.Save(active, base+5, honk.Frame{Active: 500}) == nil {
		t.Fatal("expected failed write")
	}
	_, err = s.sql.Exec("DROP TRIGGER fail_active")
	must(t, err)
	must(t, s.Save(active, base+5, honk.Frame{Active: 30}))
	for _, tc := range []struct{ end, samples, max int64 }{{5, 1, 0}, {10, 2, 30}} {
		for _, span := range []int64{3600, 86400} {
			r := traffic(t, s, base+tc.end, base-span, base+tc.end)
			p := r.ActiveTrend[len(r.ActiveTrend)-1]
			if p.Samples != tc.samples || p.Active != tc.max || p.Until != base+tc.end {
				t.Fatalf("span %d: %+v", span, p)
			}
		}
	}
}

func TestIncidentLifecycle(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	path := filepath.Join(t.TempDir(), "incidents.db")
	s := openTest(t, path)
	must(t, s.Save(out, base, frame("a", 10)))
	must(t, s.Failure("out", base+5, honk.ErrAuth))
	must(t, s.Failure("dns", base+6, honk.ErrUnsupported))
	must(t, s.Close())
	s = openTest(t, path)
	must(t, s.Failure("out", base+15, honk.ErrFormat))
	must(t, s.Failure("out", base+15, honk.ErrAuth)) // duplicate
	must(t, s.Save(out, base+10, frame("a", 12)))    // older response cannot recover the incident
	events, err := s.Incidents(t.Context(), base+15)
	must(t, err)
	want := Incident{Kind: "out", Started: base + 5, LastFailure: base + 15, Failures: 2, Message: honk.ErrFormat.Error()}
	if len(events) != 2 || events[0] != want || events[1].Kind != "dns" {
		t.Fatal(events)
	}
	// A failed commit must not close the incident or announce a recovery.
	_, err = s.sql.Exec("CREATE TRIGGER fail_job BEFORE UPDATE ON jobs BEGIN SELECT RAISE(ABORT,'test failure'); END")
	must(t, err)
	if s.Save(out, base+20, frame("a", 15)) == nil {
		t.Fatal("expected failed write")
	}
	events, err = s.Incidents(t.Context(), base+20)
	must(t, err)
	if events[0] != want || strings.Contains(logs.String(), "采集恢复") {
		t.Fatal(events, logs.String())
	}
	_, err = s.sql.Exec("DROP TRIGGER fail_job")
	must(t, err)
	must(t, s.Save(out, base+20, frame("a", 15)))
	must(t, s.Save(out, base+25, frame("a", 17)))
	must(t, s.Failure("out", base+15, honk.ErrAuth))
	want.Recovered = base + 20
	events, err = s.Incidents(t.Context(), base+25)
	must(t, err)
	if len(events) != 2 || events[0].Kind != "dns" || events[1] != want ||
		strings.Count(logs.String(), "out 采集失败") != 1 || strings.Count(logs.String(), "out 采集恢复") != 1 {
		t.Fatal(events, logs.String())
	}
	must(t, s.Failure("out", base+30, honk.ErrAuth))
	must(t, s.Prune(base+SummaryTTL+21))
	events, err = s.Incidents(t.Context(), base+SummaryTTL+21)
	must(t, err)
	if len(events) != 2 || events[0].Started != base+30 || events[1].Kind != "dns" {
		t.Fatal(events)
	}
	var count int
	must(t, s.sql.QueryRow("SELECT count(*) FROM incidents").Scan(&count))
	if count != 2 {
		t.Fatal(count)
	}
}

func TestUsageRetryAndPendingHour(t *testing.T) {
	s := openTest(t, "")
	hour := time.Date(2026, 5, 1, 2, 0, 0, 0, time.UTC).Unix()
	day := func(ts int64) Day {
		t.Helper()
		c, err := s.Calendar(t.Context(), ts, time.UTC, Filters{})
		must(t, err)
		return c.Days[len(c.Days)-1]
	}
	f := honk.Frame{Hours: []honk.Hour{{At: hour - 7200, Values: honk.Values{Down: 12}}}}
	must(t, s.Save(usage, hour, f))
	if d := day(hour); !d.Pending || d.Expected != 3 || d.Samples != 1 {
		t.Fatal(d)
	}
	f.Hours = append(f.Hours, honk.Hour{At: hour}) // valid zero in the new hour
	must(t, s.Save(usage, hour+30, f))
	f.Hours[1].Down = 101
	must(t, s.Save(usage, hour+10, f)) // stale
	must(t, s.Save(usage, hour+30, f)) // duplicate
	if d := day(hour + 30); d.Pending || d.Samples != 2 || d.Expected != 3 || d.Down != 12 {
		t.Fatal(d)
	}
	must(t, s.Save(usage, hour+300, f))
	if d := day(hour + 300); d.Pending || d.Samples != 2 || d.Down != 113 {
		t.Fatal(d)
	}
	if d := day(hour + 3600); !d.Pending || d.Samples != 2 || d.Expected != 4 {
		t.Fatal(d)
	}
	c, err := s.Calendar(t.Context(), hour+3600, time.UTC, Filters{Include: Terms{Device: []string{"test"}}})
	must(t, err)
	if c.Days[89].Pending {
		t.Fatal("connection samples cannot wait for usage sync")
	}
}
