package collector

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/store"
)

type Source interface {
	Fetch(context.Context, honk.Job) (honk.Frame, error)
}

// A successful usage request at the hour boundary can still lack the new bucket.
func poll(ctx context.Context, s *store.Store, client Source, j honk.Job, ts int64) (missingHour bool) {
	deadline, cancel := context.WithTimeout(ctx, time.Duration(min(12, j.Seconds))*time.Second)
	defer cancel()
	f, err := client.Fetch(deadline, j)
	if ctx.Err() != nil {
		return false
	}
	if err == nil {
		if err = s.Save(j, ts, f); err == nil {
			return j.Kind == "usage" && !slices.ContainsFunc(f.Hours, func(h honk.Hour) bool {
				return h.At == ts/3600*3600
			})
		}
		log.Printf("%s 存储失败 %v", j.Kind, err)
		err = errors.New("数据库写入失败")
	}
	if err = s.Failure(j.Kind, ts, err); err != nil {
		log.Printf("%s 状态写入失败 %v", j.Kind, err)
	}
	return j.Kind == "usage"
}

func collect(ctx context.Context, s *store.Store, client Source, j honk.Job, t time.Time) {
	if !poll(ctx, s, client, j, t.Unix()) {
		return
	}
	retry := t.Truncate(time.Hour).Add(30 * time.Second)
	if !t.Before(retry) {
		return
	}
	// Keep the retry on the usage worker and leave the next regular tick aligned.
	select {
	case <-ctx.Done():
	case <-time.After(time.Until(retry)):
		poll(ctx, s, client, j, time.Now().Unix())
	}
}

// Align all jobs to the wall clock. A slow request skips ticks instead of overlapping.
func loop(ctx context.Context, period time.Duration, fn func(time.Time)) {
	for ctx.Err() == nil {
		now := time.Now()
		fn(now)
		next := time.Now().Truncate(period).Add(period)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}

func Run(ctx context.Context, s *store.Store, client Source) {
	var wg sync.WaitGroup
	for _, j := range honk.Jobs {
		wg.Go(func() {
			loop(ctx, time.Duration(j.Seconds)*time.Second, func(t time.Time) { collect(ctx, s, client, j, t) })
		})
	}
	wg.Go(func() {
		loop(ctx, time.Minute, func(t time.Time) {
			if err := s.Prune(t.Unix() / 60 * 60); err != nil {
				log.Printf("清理失败 %v", err)
			}
		})
	})
	wg.Wait()
}
