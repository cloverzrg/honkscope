package collector

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/store"
)

type source func(context.Context, honk.Job) (honk.Frame, error)

func (f source) Fetch(ctx context.Context, j honk.Job) (honk.Frame, error) { return f(ctx, j) }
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
