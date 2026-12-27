// Command mockhonk provides synthetic traffic on a local, isolated API.
// It is deliberately excluded from the production image.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/store"
)

type object = map[string]any

const epoch = "2026-01-01T00:00:00Z"

var connections = [...]struct {
	out, target string
	device      int
	weight      float64
}{
	{"Final", "cdn.example.org", 23, 14}, {"Final", "media.example.com", 23, 6}, {"Final", "static.example.com", 31, 5},
	{"Direct", "updates.example.net", 18, 8}, {"Direct", "cloud.example.org", 28, 3}, {"Direct", "", 31, 1.3},
	{"Proxy", "video.example.net", 29, 5}, {"Proxy", "files.example.org", 23, 2}, {"Streaming", "media.example.org", 36, 3},
	{"Final", "images.example.net", 29, 2}, {"Direct", "backup.example.net", 36, 0.9}, {"Proxy", "git.example.org", 18, 0.5},
	{"Direct", "223.5.5.5", 28, 0.7},
}
var names = []string{"Final", "Direct", "Proxy", "Streaming"}

// A repeating pattern with independent peaks and a known cumulative integral.
const cycle = 720

var curves [len(connections)][cycle + 1]int64

func init() {
	for i, x := range connections {
		for t := 0; t < cycle; t++ {
			p := float64(t)
			dx := math.Abs(float64((t+i*79)%cycle) - 450)
			wave := 0.6 + 0.4*math.Sin(p/18+float64(i)) + 0.2*math.Cos(p/9+float64(i)) + 0.25*math.Sin(p/29)
			burst := 7*math.Exp(-dx*dx/490) + 2*math.Exp(-math.Pow((p-132)/19, 2))
			curves[i][t+1] = curves[i][t] + int64(54000*x.weight*math.Max(.1, wave+burst))
		}
	}
}
func str(n int64) string { return strconv.FormatInt(n, 10) }
func snapshot(path string, t time.Time) any {
	tick := t.Unix() / 5
	ts := t.UTC().Format(time.RFC3339)
	switch path {
	case "runtime":
		p := float64(tick % cycle)
		active := 80 + int(18*math.Sin(p/24)+7*math.Cos(p/6)+160*math.Exp(-math.Pow((p-450)/12, 2)))
		return object{"traffic": object{"sampled_at": ts, "connections": object{"total": active}}}
	case "x-honk/dns/stats":
		n := t.Unix() / 60
		return object{"counter_since": epoch, "observed_at": ts, "counters": object{
			"cache_hit": str(n * 84), "cache_miss": str(n * 16), "cache_stale": str(n), "outcome_positive": str(n * 92),
			"outcome_nxdomain": str(n * 4), "outcome_nodata": str(n * 2), "outcome_servfail": str(n), "outcome_rejected": str(n),
		}}
	case "x-honk/runtime/usage":
		var buckets []object
		for i := 0; i < 2160; i++ {
			h := t.UTC().Truncate(time.Hour).Add(-time.Duration(i) * time.Hour)
			if i == 5 {
				continue
			}
			n := int64((1.2 + math.Sin(float64(h.Unix()/3600)/4)) * 2400000000)
			buckets = append(buckets, object{"bucket_start": h.Format(time.RFC3339), "date": nil, "download_bytes": str(n), "upload_bytes": str(n / 7), "connections": str(n / 490000)})
		}
		return object{"granularity": "hour", "buckets": buckets}
	}
	totals := map[string]int64{}
	uploads := map[string]int64{}
	var tcp, out, rules []object
	for i, c := range connections {
		total := tick/cycle*curves[i][cycle] + curves[i][tick%cycle]
		up := total / int64(3+i%7)
		if i == 10 {
			up = total * 3
		}
		totals[c.out] += total
		uploads[c.out] += up
		mac := fmt.Sprintf("02:00:00:aa:0b:%02x", c.device)
		if c.device == 31 {
			mac = ""
		}
		tcp = append(tcp, object{"id": strconv.Itoa(i), "src": fmt.Sprintf("192.0.2.%d:12345", c.device),
			"src_mac": mac, "domain": c.target, "dst": "198.51.100.17:443", "outbound": c.out, "started_at": epoch,
			"download_bytes": str(total), "upload_bytes": str(up)})
	}
	for i, name := range names {
		down, up := totals[name]*10/9, uploads[name]*10/9
		out = append(out, object{"name": name, "active_connections": len(tcp) / 4, "total_connections": str(tick * int64(6-i)),
			"errors": str(tick / int64(351+i*43)), "download_bytes": str(down), "upload_bytes": str(up)})
		kind := "rule"
		if i == 0 {
			kind = "fallback"
		}
		expr := []string{"fallback: Final", "dip(geoip:private) → Direct", "domain(suffix:example.net) → Proxy", "domain(full:media.example.org) → Streaming"}
		rules = append(rules, object{"rule_id": "traffic:" + strconv.Itoa(i), "expression": expr[i], "outbound": name, "kind": kind, "download_bytes": str(down), "upload_bytes": str(up)})
	}
	switch path {
	case "runtime/outbounds":
		return object{"observed_at": ts, "outbounds": out, "counter_since": epoch}
	case "connections":
		return object{"observed_at": ts, "visibility": "partial", "truncated": false, "instance_id": "demo", "tcp": tcp, "udp": []any{}}
	case "rules":
		return object{"rules": rules, "generation_id": "demo-01"}
	}
	return nil
}

func api(now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		if p == "auth/login" {
			var login map[string]string
			if json.NewDecoder(r.Body).Decode(&login) != nil || login["username"] != "mock" || login["password"] != "mock" {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(object{"token": "local-test-only"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer local-test-only" {
			w.WriteHeader(401)
			return
		}
		data := snapshot(p, now())
		if data == nil {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(data)
	})
}

func seed(path string) error {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return fmt.Errorf("只允许初始化新文件")
	}
	s, err := store.Open(path)
	if err != nil {
		return err
	}
	defer s.Close()
	end := time.Now().Unix() / 5 * 5
	t := end/60*60 - 3900
	mock := httptest.NewServer(api(func() time.Time { return time.Unix(t, 0) }))
	defer mock.Close()
	c, err := honk.New(mock.URL, "mock", "mock")
	if err != nil {
		return err
	}
	for ; t <= end; t += 5 {
		for _, j := range honk.Jobs {
			if (j.Kind != "usage" && t%j.Seconds != 0) || (j.Kind == "usage" && t != end) {
				continue
			}
			f, e := c.Fetch(context.Background(), j)
			if e != nil {
				return e
			}
			if e = s.Save(j, t, f); e != nil {
				return e
			}
		}
	}
	return nil
}

func main() {
	addr := flag.String("listen", "127.0.0.1:19090", "模拟 API 监听地址")
	path := flag.String("seed", "", "向新建测试库写入 65 分钟模拟流量后退出")
	flag.Parse()
	if *path != "" {
		if err := seed(*path); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.Print("本地模拟 honk · ", *addr)
	srv := http.Server{Addr: *addr, Handler: api(time.Now), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
