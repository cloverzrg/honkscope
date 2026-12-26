package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
)

const base int64 = 1800000000

var out, flows, rules, dns, usage = honk.Jobs[0], honk.Jobs[1], honk.Jobs[2], honk.Jobs[3], honk.Jobs[4]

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
	if len(stats) != 5 || stats[4].State != "unsupported" || stats[3].State != "ok" {
		t.Fatal(stats)
	}
}
