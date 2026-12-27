package ipinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

const (
	latest   = "https://api.github.com/repos/metowolf/qqwry.dat/releases/latest"
	download = "https://github.com/metowolf/qqwry.dat/releases/download/"
	maxSize  = 64 << 20
)

// Library publishes immutable snapshots. Queries never wait for network or disk.
type Library struct {
	current atomic.Pointer[database]
	failed  atomic.Bool
	mmdb    mmdbCatalog
}

type Status struct {
	Version string
	Failed  bool
	Sources []SourceStatus
}

func (l *Library) Status() Status {
	s := Status{Failed: l.failed.Load(), Sources: l.mmdb.status()}
	if db := l.current.Load(); db != nil {
		s.Version = db.version
	}
	return s
}

func (l *Library) Lookup(name string) string {
	return l.lookupAll(name)
}

func (l *Library) load(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if stat.Size() > maxSize || !stat.Mode().IsRegular() {
		return errFormat
	}
	data := make([]byte, stat.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return err
	}
	db, err := parse(data)
	if err == nil {
		l.current.Store(db)
	}
	return err
}

func (l *Library) Run(ctx context.Context, path string) {
	if err := l.load(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取纯真 IP 库失败 %v", err)
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	for ctx.Err() == nil {
		err := l.update(ctx, client, path)
		l.failed.Store(err != nil)
		delay := 24 * time.Hour
		if err != nil && ctx.Err() == nil {
			log.Printf("检查纯真 IP 库失败，1 小时后重试 %v", err)
			delay = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func fetch(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub HTTP %d", res.StatusCode)
	}
	var buf bytes.Buffer
	if res.ContentLength > 0 && res.ContentLength <= limit {
		buf.Grow(int(res.ContentLength) + bytes.MinRead)
	}
	if _, err = buf.ReadFrom(io.LimitReader(res.Body, limit+1)); err != nil {
		return nil, err
	}
	if int64(buf.Len()) > limit {
		return nil, errors.New("下载文件过大")
	}
	return buf.Bytes(), nil
}

func (l *Library) update(ctx context.Context, client *http.Client, path string) error {
	meta, err := fetch(ctx, client, latest, 1<<20)
	if err != nil {
		return err
	}
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name, Digest string
			Size         int
		}
	}
	if err = json.Unmarshal(meta, &release); err != nil {
		return err
	}
	date, err := time.Parse("20060102", release.Tag)
	if err != nil {
		return err
	}
	version := date.Format(time.DateOnly)
	if l.Status().Version >= version {
		return nil
	}
	for _, a := range release.Assets {
		if a.Name != "qqwry.dat" || a.Size <= 0 || a.Size > maxSize {
			continue
		}
		data, err := fetch(ctx, client, download+release.Tag+"/qqwry.dat", int64(a.Size))
		if err != nil {
			return err
		}
		if len(data) != a.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != a.Digest {
			return errors.New("纯真 IP 库文件校验失败")
		}
		db, err := parse(data)
		if err != nil || db.version != version {
			return errFormat
		}
		if err = replace(path, data); err != nil {
			return err
		}
		l.current.Store(db)
		return nil
	}
	return errors.New("找不到有效的 qqwry.dat 下载文件")
}

func replace(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".qqwry-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
