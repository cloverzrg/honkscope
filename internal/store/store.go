// Package store owns the SQLite schema and the transaction boundary for a poll.
package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	DetailTTL  int64 = 7 * 86400
	SummaryTTL int64 = 90 * 86400
)

type Store struct {
	db    *gorm.DB
	sql   *sql.DB
	write sync.Mutex
}

// Dimensions are interned once. Metrics contain only changed counters.
// Pulses distinguish valid zeroes from missed polls.
const schema = `
CREATE TABLE IF NOT EXISTS jobs(
 kind TEXT PRIMARY KEY, first INTEGER NOT NULL DEFAULT 0, success INTEGER NOT NULL DEFAULT 0,
 attempt INTEGER NOT NULL, records INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL, message TEXT NOT NULL,
 truncated INTEGER NOT NULL DEFAULT 0, visibility TEXT NOT NULL DEFAULT '', epoch TEXT NOT NULL DEFAULT '',
 snapshot BLOB, active INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS incidents(
 id INTEGER PRIMARY KEY, kind TEXT NOT NULL, started INTEGER NOT NULL, last_failure INTEGER NOT NULL,
 failures INTEGER NOT NULL, message TEXT NOT NULL, recovered INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS open_incident ON incidents(kind) WHERE recovered=0;
CREATE INDEX IF NOT EXISTS expire_incidents ON incidents(recovered);
CREATE TABLE IF NOT EXISTS series(
 id INTEGER PRIMARY KEY, kind TEXT NOT NULL, outbound TEXT NOT NULL, device TEXT NOT NULL, target TEXT NOT NULL,
 label TEXT NOT NULL, version TEXT NOT NULL, last_used INTEGER NOT NULL, UNIQUE(kind,outbound,device,target,label,version)
);
CREATE INDEX IF NOT EXISTS expire_series ON series(last_used);
CREATE TABLE IF NOT EXISTS metric(
 kind TEXT NOT NULL, res INTEGER NOT NULL, ts INTEGER NOT NULL, sid INTEGER NOT NULL, ip TEXT NOT NULL,
 d INTEGER NOT NULL, u INTEGER NOT NULL, n INTEGER NOT NULL, e INTEGER NOT NULL,
 PRIMARY KEY(kind,res,ts,sid)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS pulse(
 kind TEXT NOT NULL, res INTEGER NOT NULL, ts INTEGER NOT NULL, samples INTEGER NOT NULL, partial INTEGER NOT NULL,
 PRIMARY KEY(kind,res,ts)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS active_connections(
 res INTEGER NOT NULL, ts INTEGER NOT NULL, peak INTEGER NOT NULL, samples INTEGER NOT NULL,
 latest INTEGER NOT NULL, prior_peak INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(res,ts)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS hours(
 ts INTEGER PRIMARY KEY, d INTEGER NOT NULL, u INTEGER NOT NULL, n INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS archive(
 ts INTEGER NOT NULL, epoch TEXT NOT NULL, outbound TEXT NOT NULL, d INTEGER NOT NULL,u INTEGER NOT NULL,n INTEGER NOT NULL,e INTEGER NOT NULL,
 PRIMARY KEY(ts,outbound)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS gaps(
 start INTEGER NOT NULL, end INTEGER NOT NULL, kind TEXT NOT NULL, outbound TEXT NOT NULL,
 d INTEGER NOT NULL,u INTEGER NOT NULL,n INTEGER NOT NULL,e INTEGER NOT NULL,
 PRIMARY KEY(end,kind,outbound)
) WITHOUT ROWID;
`

func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: "_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL"}
	db, err := gorm.Open(sqlite.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(6)
	if err = db.Exec(schema).Error; err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{db: db, sql: pool}, nil
}

func (s *Store) Close() error { return s.sql.Close() }

func (s *Store) transaction(fn func(*sql.Tx) error) error {
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Prune(now int64) error {
	return s.transaction(func(tx *sql.Tx) error {
		for res, ttl := range map[int]int64{5: DetailTTL, 60: SummaryTTL} {
			if _, err := tx.Exec("DELETE FROM active_connections WHERE res=? AND ts<?", res, now-ttl); err != nil {
				return err
			}
			for _, table := range []string{"metric", "pulse"} {
				for _, kind := range []string{"out", "flows", "rules", "dns"} {
					stmt := fmt.Sprintf("DELETE FROM %s WHERE kind=? AND res=? AND ts<?", table)
					if _, err := tx.Exec(stmt, kind, res, now-ttl); err != nil {
						return err
					}
				}
			}
		}
		for _, q := range []string{
			"DELETE FROM series WHERE last_used<?",
			"DELETE FROM hours WHERE ts<?",
			"DELETE FROM gaps WHERE end<?",
			"DELETE FROM archive WHERE ts<?",
			"DELETE FROM incidents WHERE recovered>0 AND recovered<?",
		} {
			if _, err := tx.Exec(q, now-SummaryTTL); err != nil {
				return err
			}
		}
		_, err := tx.Exec("UPDATE jobs SET snapshot=NULL,epoch='',success=0,records=0,active=0 WHERE success>0 AND success<?", now-SummaryTTL)
		return err
	})
}
