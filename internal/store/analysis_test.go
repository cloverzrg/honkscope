package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
)

func TestMainDomain(t *testing.T) {
	for host, want := range map[string]string{
		"video.cdn.example.co.uk": "example.co.uk", "a.team.github.io": "team.github.io",
		"a.example.org": "example.org", "a.lab.lan": "a.lab.lan", "co.uk": "co.uk", "server": "server",
		"192.0.2.20": "192.0.2.20", "2001:db8::1": "2001:db8::1", "未知目标": "未知目标",
		"a.例子.com": "例子.com", "a.xn--fsqu00a.com": "例子.com",
	} {
		if got := mainDomain(host); got != want {
			t.Errorf("%s => %s want %s", host, got, want)
		}
	}
}

func TestCrossAnalysis(t *testing.T) {
	s := openTest(t, "")
	ctx := t.Context()
	f := honk.Frame{Epoch: "a", Entries: map[string]honk.Entry{}}
	must(t, s.Save(flows, base, f))
	for i, p := range []Path{
		{"NAS", "Proxy", "a.example.org", 6, 2},
		{"NAS", "Proxy", "b.example.org", 4, 1},
		{"NAS", "Direct", "a.example.org", 2, 5},
		{"Phone", "Proxy", "c.example.com", 8, 10},
	} {
		f.Entries[fmt.Sprint(i)] = honk.Entry{
			Series: honk.Series{Device: p.Device, Target: p.Target, Out: p.Out},
			Values: honk.Values{Down: p.Down, Up: p.Up},
			IP:     map[string]string{"NAS": "192.0.2.1", "Phone": "192.0.2.2"}[p.Device],
		}
	}
	must(t, s.Save(flows, base+5, f))
	must(t, s.Save(flows, base+10, f))
	must(t, s.Save(flows, base+20, f)) // no pulse for the missing interval
	of := honk.Frame{Epoch: "1", Entries: map[string]honk.Entry{}}
	for _, v := range []string{"Direct", "Proxy"} {
		of.Entries[v] = honk.Entry{Series: honk.Series{Out: v}}
	}
	must(t, s.Save(out, base, of))
	for k, v := range of.Entries {
		v.Down = 20
		of.Entries[k] = v
	}
	must(t, s.Save(out, base+5, of))
	filter := Filters{
		Group:   true,
		Include: Terms{Out: []string{"Direct", "Proxy"}, Device: []string{"NAS", "Phone"}},
		Exclude: Terms{Out: []string{"Direct"}, Device: []string{"Phone"}},
	}
	q := Query{From: base, To: base + 20, Filters: filter}
	r, err := s.Traffic(ctx, base+20, q)
	must(t, err)
	if len(r.Outbounds) != 1 || r.Total.Down != 20 || r.Trend[0].Down != 20 || r.Sample.Down != 18 ||
		r.Selected.Down != 10 || r.Selected.Up != 3 || len(r.Targets) != 1 ||
		r.Targets[0].Name != "example.org" || len(r.Devices) != 1 {
		t.Fatalf("aggregation: %+v", r)
	}
	if len(r.SelectedTrend) != 4 || r.SelectedTrend[0].Down != 10 || r.SelectedTrend[1].Down != 0 || r.SelectedTrend[1].Samples != 1 || r.SelectedTrend[2].Samples != 0 {
		t.Fatal(r.SelectedTrend)
	}
	q.Expand = "example.org"
	expanded, err := s.Traffic(ctx, base+20, q)
	must(t, err)
	if expanded.Selected != r.Selected || len(expanded.Targets) != 2 || expanded.Targets[0].Name != "a.example.org" {
		t.Fatal(expanded.Targets)
	}
	q.Expand = ""
	devices, err := s.Options(ctx, "device", "192.0.2.1")
	must(t, err)
	if len(devices) != 1 || devices[0].Name != "NAS" || devices[0].IP != "192.0.2.1" {
		t.Fatal(devices)
	}
	paths, err := s.Paths(ctx, base+20, q, "total")
	must(t, err)
	if paths.DeviceIPs["NAS"] != "192.0.2.1" || len(paths.Paths) != 1 || paths.Paths[0] != (Path{"NAS", "Proxy", "example.org", 10, 3}) {
		t.Fatal(paths)
	}
	for _, tc := range []struct {
		keyword string
		down    int64
	}{{"", 10}, {"b.example", 4}, {"%", 0}} {
		q.Filters.Group = false
		q.Filters.Include.Domain = []string{"example.org"}
		q.Filters.Include.Keyword = nil
		if tc.keyword != "" {
			q.Filters.Include.Keyword = []string{tc.keyword}
		}
		q.From, q.To = base-base%86400, base-base%86400+86400
		now := q.To + 5
		daily, err := s.Calendar(ctx, now, time.UTC, q.Filters)
		must(t, err)
		d := daily.Days[88]
		r, err = s.Traffic(ctx, now, q)
		must(t, err)
		paths, err = s.Paths(ctx, now, q, "down")
		must(t, err)
		if !daily.Filtered || d.Samples != 2 || d.Expected != 17280 || d.Down != tc.down || r.Selected.Down != d.Down || paths.Selected.Down != d.Down || daily.Days[87].Samples != 0 {
			t.Fatal(d, r.Selected, paths)
		}
	}
	options, err := s.Options(ctx, "domain", "org")
	must(t, err)
	if len(options) != 1 || options[0].Name != "example.org" {
		t.Fatal(options)
	}

	idn := honk.Frame{Epoch: "a", Entries: map[string]honk.Entry{
		"idn": {Series: honk.Series{Device: "NAS", Target: "cdn.例子.com", Out: "Proxy"}},
		"ace": {Series: honk.Series{Device: "NAS", Target: "cdn.xn--fsqu00a.com", Out: "Proxy"}},
		"ip6": {Series: honk.Series{Device: "NAS", Target: "2001:DB8::1", Out: "Proxy"}},
	}}
	must(t, s.Save(flows, base+25, idn))
	for k, v := range idn.Entries {
		v.Down = map[string]int64{"idn": 1, "ace": 1, "ip6": 3}[k]
		idn.Entries[k] = v
	}
	must(t, s.Save(flows, base+30, idn))
	for _, search := range []string{"例子", "xn--fsqu00a"} {
		options, err = s.Options(ctx, "domain", search)
		must(t, err)
		if len(options) != 1 || options[0].Name != "例子.com" {
			t.Fatal(search, options)
		}
	}
	q = Query{From: base + 25, To: base + 30, Filters: Filters{Include: Terms{Keyword: []string{"db8"}}}}
	r, err = s.Traffic(ctx, base+30, q)
	must(t, err)
	if r.Selected.Down != 3 {
		t.Fatal(r.Selected)
	}
}

func TestDeviceInspector(t *testing.T) {
	s := openTest(t, "")
	f := honk.Frame{Epoch: "1", Entries: map[string]honk.Entry{}}
	must(t, s.Save(flows, base, f))
	for i, p := range []Path{
		{"NAS", "Proxy", "files.example.org", 11, 4},
		{"NAS", "Proxy", "cdn.example.org", 3, 8},
		{"Phone", "Proxy", "cdn.example.org", 7, 2},
		{"Phone", "Proxy", "other.net", 31, 3},
		{"Phone", "Direct", "files.example.org", 41, 5},
		{"PC", "Proxy", "2001:db8::1", 2, 1},
	} {
		f.Entries[fmt.Sprint(i)] = honk.Entry{
			Series: honk.Series{Device: p.Device, Out: p.Out, Target: p.Target},
			Values: honk.Values{Down: p.Down, Up: p.Up},
		}
	}
	must(t, s.Save(flows, base+5, f))
	for _, tc := range []struct {
		domain, target, expand, exclude string
		group                           bool
		count                           int
		device                          string
		down                            int64
	}{
		{"example.org", "", "", "", true, 2, "NAS", 14},
		{"example.org", "", "", "cdn", false, 1, "NAS", 11},
		{"", "files.example.org", "example.org", "", true, 1, "NAS", 11},
		{"", "cdn.example.org", "", "", true, 2, "Phone", 7},
		{"", "2001:db8::1", "", "", false, 1, "PC", 2},
		{"", "files.example.org", "", "files", true, 0, "", 0},
		{"absent.net", "", "", "", true, 0, "", 0},
	} {
		q := Query{From: base, To: base + 5, Expand: tc.expand, Filters: Filters{
			Group: tc.group, Include: Terms{Out: []string{"Proxy"}},
		}}
		if tc.exclude != "" {
			q.Filters.Exclude.Keyword = []string{tc.exclude}
		}
		before, err := s.Traffic(t.Context(), base+5, q)
		must(t, err)
		q.DeviceForDomain, q.DeviceForTarget = tc.domain, tc.target
		q.DevicePage = 42
		after, err := s.Traffic(t.Context(), base+5, q)
		must(t, err)
		if after.DeviceCount != tc.count || len(after.Devices) != tc.count ||
			(tc.count > 0 && (after.Devices[0].Name != tc.device || after.Devices[0].Down != tc.down)) {
			t.Fatal(tc, after.Devices)
		}
		after.Devices, after.DeviceCount = before.Devices, before.DeviceCount
		if !reflect.DeepEqual(before, after) {
			t.Fatal("device inspection changed other traffic data", tc)
		}
	}
}

func TestRulesOutboundFilter(t *testing.T) {
	s := openTest(t, "")
	save := func(at int64, down int64) {
		f := honk.Frame{Epoch: "1", Entries: map[string]honk.Entry{}}
		for _, row := range []struct{ id, out string }{{"a", "Proxy"}, {"b", "Direct"}} {
			f.Entries[row.id] = honk.Entry{
				Series: honk.Series{Label: row.id, Version: "1", Target: row.id, Out: row.out},
				Values: honk.Values{Down: down, Connections: down},
			}
		}
		must(t, s.Save(rules, at, f))
	}
	save(base, 0)
	save(base+30, 4)
	all, err := s.Breakdown(t.Context(), base+30, Query{From: base, To: base + 30}, "rules")
	must(t, err)
	picked, err := s.Breakdown(t.Context(), base+30, Query{From: base, To: base + 30, Filters: Filters{Include: Terms{Out: []string{"Proxy"}}}}, "rules")
	must(t, err)
	if len(all.Rows) != 2 || len(picked.Rows) != 1 || picked.Rows[0].Out != "Proxy" || picked.Rows[0].Down != 4 {
		t.Fatal(all.Rows, picked.Rows)
	}
}

func TestCalendarDSTAndGlobal(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	must(t, err)
	for _, tc := range []struct {
		month time.Month
		day   int
		hours int64
	}{{3, 8, 23}, {11, 1, 25}} {
		s := openTest(t, "")
		start := time.Date(2026, tc.month, tc.day, 0, 0, 0, 0, loc)
		now := start.AddDate(0, 0, 1).Unix() + 3600
		must(t, s.Save(usage, now, honk.Frame{Hours: []honk.Hour{{At: start.Unix(), Values: honk.Values{Down: 100}}, {At: now - 3600, Values: honk.Values{Down: 7}}}}))
		c, err := s.Calendar(t.Context(), now, loc, Filters{Group: true})
		must(t, err)
		d := c.Days[88]
		if c.Filtered || d.At != start.Unix() || d.Expected != tc.hours || d.Samples != 1 || d.Down != 100 || c.Days[89].Down != 7 {
			t.Fatal(d)
		}
		c, err = s.Calendar(t.Context(), now, loc, Filters{Exclude: Terms{Keyword: []string{"test"}}})
		must(t, err)
		if c.Days[88].Expected != tc.hours*720 || c.Days[88].Samples != 0 {
			t.Fatal(c)
		}
	}
}

func TestPathConservation(t *testing.T) {
	rows := map[pathKey]honk.Values{}
	for i := range 205 {
		rows[pathKey{fmt.Sprint(i), "Shared", fmt.Sprintf("host-%d.org", 204-i)}] = honk.Values{Down: int64(i), Up: int64(204 - i)}
	}
	for _, metric := range []string{"up", "down", "total"} {
		paths := compactPaths(rows, metric)
		var down, up int64
		for _, p := range paths {
			if p.Out != "Shared" {
				t.Fatal(p)
			}
			down += p.Down
			up += p.Up
		}
		if len(paths) > 21 || down != 20910 || up != 20910 {
			t.Fatal(paths)
		}
	}
}

func TestFilterResolutionAndCoverage(t *testing.T) {
	s := openTest(t, "")
	must(t, s.Save(flows, base, flow(100)))
	must(t, s.Save(flows, base+5, flow(110)))
	f := flow(115)
	f.Truncated = true
	must(t, s.Save(flows, base+10, f))
	ctx := t.Context()
	filters := Filters{Include: Terms{Keyword: []string{"other", "example"}}}
	for _, tc := range []struct{ age, span, res int64 }{
		{7200, 7200, 5}, {7205, 7201, 60}, {DetailTTL, 3600, 5}, {DetailTTL + 5, 3600, 60}, {SummaryTTL, SummaryTTL, 60},
	} {
		q := Query{From: base, To: base + tc.span, Filters: filters}
		r, err := s.Traffic(ctx, base+tc.age, q)
		must(t, err)
		p, err := s.Paths(ctx, base+tc.age, q, "total")
		must(t, err)
		var bytes, samples, partial int64
		for _, point := range r.SelectedTrend {
			bytes += point.Down
			samples += point.Samples
			partial += point.Partial
		}
		if r.Resolution != tc.res || r.Window != p.Window || r.Selected != p.Selected || bytes != 15 || samples != 2 || partial != 1 {
			t.Fatal(tc, r.Window, p.Selected, bytes, samples, partial)
		}
	}
	c, err := s.Calendar(ctx, base+60, time.FixedZone("quarter", 20700), filters)
	must(t, err)
	if d := c.Days[89]; d.Down != 15 || d.Partial != 1 || d.Samples != 2 {
		t.Fatal(d)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = s.Calendar(cancelCtx, base+60, time.UTC, filters); err == nil {
		t.Fatal("query ignored cancellation")
	}
}

func TestDomainAndKeywordExclusion(t *testing.T) {
	f := Filters{Group: true, Include: Terms{Domain: []string{"example.org"}, Target: []string{"elsewhere.net"}}, Exclude: Terms{Target: []string{"one.example.org"}, Keyword: []string{"private"}}}
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"elsewhere.net", true}, {"two.example.org", true}, {"one.example.org", false},
		{"private.example.org", false}, {"sub.elsewhere.net", false},
	} {
		if _, _, ok := f.match(pathKey{Target: tc.host}); ok != tc.want {
			t.Fatal(tc)
		}
	}
}
