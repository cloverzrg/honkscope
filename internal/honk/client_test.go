package honk

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentSessionAndRefresh(t *testing.T) {
	var count atomic.Int32
	var expired atomic.Bool
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			var login map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&login) != nil || login["username"] != "reader" || login["password"] != "fixture" {
				t.Error("unexpected login")
			}
			fmt.Fprintf(w, `{"token":"test%d"}`, count.Add(1))
		case "/api/v1/connections":
			if r.URL.Query().Get("limit") != "1000" || r.URL.Query().Get("detail") != "full" {
				t.Error("missing query parameters")
			}
			if expired.Load() && r.Header.Get("Authorization") != "Bearer test2" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"instance_id":"inst","truncated":false,"visibility":"partial","tcp":[{"id":"a","src":"[::1]:44","dst":"[2001:db8::1]:443","domain":null,"src_mac":null,"outbound":"Final","download_bytes":"90","upload_bytes":null}],"udp":[]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer h.Close()
	c, err := New(h.URL+"/", "reader", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	for phase := 1; phase <= 2; phase++ {
		expired.Store(phase == 2)
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				f, e := c.Fetch(t.Context(), Jobs[1])
				if e != nil || len(f.Entries) != 1 {
					t.Errorf("fetch %v %v", f, e)
					return
				}
				for _, v := range f.Entries {
					if v.Device != "::1" || v.Target != "2001:db8::1" || v.Down != 90 || !v.MissingUp {
						t.Errorf("unexpected %+v", v)
					}
				}
			})
		}
		wg.Wait()
		if int(count.Load()) != phase {
			t.Fatalf("%d logins", count.Load())
		}
	}
	if _, err = c.Fetch(t.Context(), Jobs[3]); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestDecode(t *testing.T) {
	for _, tc := range []struct {
		kind, body string
		ok         bool
	}{
		{"active", `{"traffic":{"connections":{"total":0}}}`, true},
		{"active", `{"traffic":{"connections":{"tcp":23,"udp":45}}}`, false},
		{"active", `{"traffic":{"connections":{"total":null}}}`, false},
		{"active", `{"traffic":{"connections":{"total":-1}}}`, false},
		{"active", `{"traffic":{"connections":{"total":0.5}}}`, false},
		{"active", `{"traffic":{"connections":{"total":"oops"}}}`, false},
		{"active", `{"traffic":{"connections":{"total":"9223372036854775808"}}}`, false},
		{"active", `{"connections":{"total":8}}`, false},
		{"out", `{"counter_since":"a","outbounds":[{"name":"x","total_connections":1,"errors":"0","download_bytes":"5250","upload_bytes":40}]}`, true},
		{"out", `{"counter_since":"a","outbounds":[{"name":"x","total_connections":1,"errors":"0","download_bytes":"-5250","upload_bytes":40}]}`, false},
		{"rules", `{"generation_id":"test","rules":[{"rule_id":"r","expression":"catch","kind":"fallback","download_bytes":"2","upload_bytes":"0"}]}`, true},
		{"dns", `{"counter_since":"x","counters":{"cache_hit":"3","outcome_nodata":"1"}}`, true},
		{"usage", `{"granularity":"hour","buckets":[{"bucket_start":"2026-05-01T02:00:00Z","download_bytes":"2","upload_bytes":"0","connections":"4"}]}`, true},
		{"flows", `{"instance_id":"instance","tcp":[]}`, false},
		{"usage", `{"granularity":"day","buckets":[]}`, false},
	} {
		_, err := decode(tc.kind, []byte(tc.body))
		if (err == nil) != tc.ok {
			t.Errorf("%s %s: %v", tc.kind, tc.body, err)
		}
	}
}

func TestRuntimeConnections(t *testing.T) {
	for _, total := range []string{"260", `"260"`} {
		f, err := decode("active", []byte(`{"traffic":{"connections":{"total":`+total+`,"tcp":10,"udp":20}}}`))
		if err != nil || f.Active != 260 {
			t.Fatalf("total %s: got %+v, %v", total, f, err)
		}
	}
}
