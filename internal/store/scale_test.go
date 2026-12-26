package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
)

func TestRankingAndLongWindow(t *testing.T) {
	s := openTest(t, "")
	f := honk.Frame{Epoch: "1", Entries: map[string]honk.Entry{}}
	must(t, s.Save(flows, base, f))
	for i := 1; i <= 205; i++ {
		id := fmt.Sprintf("item-%d", i)
		f.Entries[id] = honk.Entry{Series: honk.Series{Out: "all", Device: id, Target: id}, Values: honk.Values{Down: int64(i), Up: int64(206 - i)}}
	}
	must(t, s.Save(flows, base+5, f))
	now := base + SummaryTTL - 60
	q := Query{From: now - SummaryTTL, To: now, TargetPage: 2, DevicePage: 1}
	r, err := s.Traffic(t.Context(), now, q)
	must(t, err)
	if r.TargetCount != 205 || len(r.Targets) != 5 || r.Targets[0].Down != 5 || r.Devices[0].Down != 105 || r.Sample.Down != 21115 {
		t.Fatalf("unexpected rankings %d %d %d", r.TargetCount, r.DeviceCount, r.Sample.Down)
	}
	q.Sort = "up"
	q.DevicePage = 9999
	r, err = s.Traffic(t.Context(), now, q)
	must(t, err)
	if r.DevicePage != 2 || r.Devices[0].Up != 5 || r.Devices[0].Down != 201 {
		t.Fatal(r.Devices)
	}
}

func TestFailedWriteDoesNotAdvanceBaseline(t *testing.T) {
	s := openTest(t, "")
	must(t, s.Save(out, base, frame("a", 10)))
	_, err := s.sql.Exec("CREATE TRIGGER reject_insert BEFORE INSERT ON metric BEGIN SELECT RAISE(ABORT,'test failure'); END")
	must(t, err)
	if s.Save(out, base+5, frame("a", 20)) == nil {
		t.Fatal("expected failure")
	}
	jobs, err := s.Status(base + 5)
	must(t, err)
	if jobs[0].Success != base {
		t.Fatal("checkpoint advanced")
	}
	_, err = s.sql.Exec("DROP TRIGGER reject_insert")
	must(t, err)
	must(t, s.Save(out, base+5, frame("a", 20)))
	r := traffic(t, s, base+5, base, base+5)
	if r.Total.Down != 10 || r.OutStats.Samples != 1 {
		t.Fatal(r)
	}
}

// The benchmark models four outbounds and twelve continuously active combinations.
// It generates the two retention tiers directly to keep fixture creation affordable.
func BenchmarkQuarter(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "quarter.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	exec := func(q string, args ...any) {
		if _, e := s.sql.Exec(q, args...); e != nil {
			b.Fatal(e)
		}
	}
	for _, kind := range []string{"out", "flows"} {
		count := 4
		if kind == "flows" {
			count = 12
		}
		for i := 0; i < count; i++ {
			dev, target := "", ""
			if kind == "flows" {
				dev = fmt.Sprintf("192.0.2.%d", i/2)
				target = fmt.Sprintf("site%d.example.org", i)
			}
			exec("INSERT INTO series(kind,outbound,device,target,label,version,last_used) VALUES(?,?,?,?,'','',?)",
				kind, fmt.Sprintf("out-%d", i%4), dev, target, base-60)
		}
		for res, seconds := range map[int64]int64{5: DetailTTL, 60: SummaryTTL} {
			exec(`WITH RECURSIVE t(x) AS (VALUES(?) UNION ALL SELECT x+? FROM t WHERE x+?<?)
      INSERT INTO pulse SELECT ?,?,x,?,0 FROM t`, base-seconds, res, res, base, kind, res, res/5)
			exec(`INSERT INTO metric SELECT p.kind,p.res,p.ts,s.id,s.device,102400*p.samples,30000*p.samples,0,0
      FROM pulse p CROSS JOIN series s WHERE p.kind=? AND res=? AND s.kind=p.kind ORDER BY p.ts,s.id`, kind, res)
		}
	}
	var bytes int64
	if err = s.sql.QueryRow("SELECT page_count*page_size FROM pragma_page_count,pragma_page_size").Scan(&bytes); err != nil {
		b.Fatal(err)
	}
	q := Query{From: base - SummaryTTL, To: base}
	b.Run("traffic", func(b *testing.B) {
		for b.Loop() {
			r, e := s.Traffic(b.Context(), base, q)
			if e != nil || r.Total.Down != SummaryTTL/5*4*102400 || r.DeviceCount != 6 {
				b.Fatal(e, r.Total, r.DeviceCount)
			}
		}
		b.ReportMetric(float64(bytes)/1048576, "MiB/db")
	})
	q.Filters = Filters{Group: true, Include: Terms{Device: []string{"192.0.2.0", "192.0.2.1"}}, Exclude: Terms{Out: []string{"out-1"}}}
	want := SummaryTTL / 5 * 3 * 102400
	b.Run("filtered", func(b *testing.B) {
		for b.Loop() {
			r, e := s.Traffic(b.Context(), base, q)
			if e != nil || r.Selected.Down != want {
				b.Fatal(e, r.Selected)
			}
		}
	})
	b.Run("paths", func(b *testing.B) {
		for b.Loop() {
			r, e := s.Paths(b.Context(), base, q, "total")
			if e != nil || r.Selected.Down != want || len(r.Paths) != 3 {
				b.Fatal(e, r)
			}
		}
	})
	b.Run("calendar", func(b *testing.B) {
		for b.Loop() {
			r, e := s.Calendar(b.Context(), base, time.UTC, q.Filters)
			if e != nil || r.Days[0].Down != 86400/5*3*102400 {
				b.Fatal(e, r.Days[0])
			}
		}
	})
}
