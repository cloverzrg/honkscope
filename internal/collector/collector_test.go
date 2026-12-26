package collector

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/store"
)

type source func(context.Context, honk.Job) (honk.Frame, error)

func (f source) Fetch(ctx context.Context, j honk.Job) (honk.Frame, error) { return f(ctx, j) }

func TestActivePoll(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	index := slices.IndexFunc(honk.Jobs, func(j honk.Job) bool { return j.Kind == "active" })
	if index == -1 || honk.Jobs[index].Path != "runtime" || honk.Jobs[index].Seconds != 5 {
		t.Fatal(honk.Jobs)
	}
	tick := int64(1800000000)
	for i, n := range []int64{32, -1, 0} {
		client := source(func(context.Context, honk.Job) (honk.Frame, error) {
			if n < 0 {
				return honk.Frame{}, honk.ErrFormat
			}
			return honk.Frame{Active: n}, nil
		})
		if poll(t.Context(), s, client, honk.Jobs[index], tick+int64(i)*5) {
			t.Fatal("unexpected usage retry")
		}
	}
	jobs, err := s.Status(tick + 15)
	if err != nil || jobs[index].State != "ok" || jobs[index].First != tick || jobs[index].Active != 0 || jobs[index].Records != 1 {
		t.Fatal(jobs, err)
	}
	r, err := s.Traffic(t.Context(), tick+15, store.Query{From: tick, To: tick + 15})
	if err != nil || len(r.ActiveTrend) != 3 || r.ActiveTrend[0].Active != 32 ||
		r.ActiveTrend[1].Samples != 0 || r.ActiveTrend[2].Samples != 1 || r.ActiveTrend[2].Active != 0 {
		t.Fatal(r.ActiveTrend, err)
	}
}

func TestIndependentRecovery(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fail := true
	client := source(func(ctx context.Context, j honk.Job) (honk.Frame, error) {
		if j.Kind == "dns" && fail {
			return honk.Frame{}, honk.ErrUnsupported
		}
		return honk.Frame{Epoch: "fixture"}, nil
	})
	for _, j := range honk.Jobs {
		poll(t.Context(), s, client, j, 1800000031)
	}
	status, err := s.Status(1800000032)
	if err != nil || status[3].State != "unsupported" || status[0].State != "ok" || status[4].Success != 1800000031 {
		t.Fatal(status, err)
	}
	fail = false
	poll(t.Context(), s, client, honk.Jobs[3], 1800000060)
	status, err = s.Status(1800000060)
	if err != nil || status[3].State != "ok" || status[0].State != "stale" {
		t.Fatal(status, err)
	}
}

func TestUsageBoundaryRetry(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		present, fail, cancel bool
		want                  []int64
	}{
		{name: "missing", want: []int64{0, 30, 300}},
		{name: "already synced", present: true, want: []int64{0, 300}},
		{name: "recover on retry", fail: true, want: []int64{0, 30, 300}},
		{name: "cancel retry", cancel: true, want: []int64{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, err := store.Open(filepath.Join(t.TempDir(), "db"))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				hour := time.Now().Truncate(time.Hour).Add(time.Hour)
				time.Sleep(time.Until(hour))
				var got []int64
				client := source(func(context.Context, honk.Job) (honk.Frame, error) {
					sec := time.Now().Unix() - hour.Unix()
					got = append(got, sec)
					if sec == 0 && tc.fail {
						return honk.Frame{}, honk.ErrAuth
					}
					if !tc.present && sec == 0 {
						return honk.Frame{Hours: []honk.Hour{{At: hour.Unix() - 3600}}}, nil
					}
					return honk.Frame{Hours: []honk.Hour{{At: hour.Unix()}}}, nil
				})
				if tc.cancel {
					time.AfterFunc(10*time.Second, cancel)
				} else {
					time.AfterFunc(301*time.Second, cancel)
				}
				j := honk.Jobs[4]
				loop(ctx, time.Duration(j.Seconds)*time.Second, func(at time.Time) { collect(ctx, s, client, j, at) })
				if !slices.Equal(got, tc.want) {
					t.Fatalf("poll times %v, want %v", got, tc.want)
				}
				if tc.fail {
					events, err := s.Incidents(t.Context(), time.Now().Unix())
					if err != nil || len(events) != 1 || events[0].Recovered != hour.Unix()+30 {
						t.Fatal(events, err)
					}
				}
			})
		})
	}
}
