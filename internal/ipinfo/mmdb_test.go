package ipinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFormatLookup(t *testing.T) {
	for _, tc := range []struct {
		region, company, city, asn, want string
	}{
		{"瑞典", "", "US,California,Los Angeles", "AS54113,FASTLY - Fastly, Inc.", "瑞典 · Fastly, Inc.\n纯真 IP：瑞典\nDB-IP：US,California,Los Angeles\nIPtoASN：AS54113,FASTLY - Fastly, Inc."},
		{"中国–浙江–杭州", "示例公司", "CN,Zhejiang,Hangzhou", "AS123,Example", "中国–浙江–杭州 · 示例公司\n纯真 IP：中国–浙江–杭州 · 示例公司\nDB-IP：CN,Zhejiang,Hangzhou\nIPtoASN：AS123,Example"},
		{"", "", "US,California", "AS123,Example", "US,California · Example\n纯真 IP：暂无记录\nDB-IP：US,California\nIPtoASN：AS123,Example"},
		{"", "", "", "AS123,Example", " · Example\n纯真 IP：暂无记录\nDB-IP：暂无记录\nIPtoASN：AS123,Example"},
		{"", "", "", "", ""},
		{"瑞典", "", "", "", "瑞典\n纯真 IP：瑞典\nDB-IP：暂无记录\nIPtoASN：暂无记录"},
		{"美国", "CloudFlare节点", "US,California", "AS13335,CLOUDFLARENET - Cloudflare, Inc.", "美国 · CloudFlare节点\n纯真 IP：美国 · CloudFlare节点\nDB-IP：US,California\nIPtoASN：AS13335,CLOUDFLARENET - Cloudflare, Inc."},
		{"", "Example", "", "", " · Example\n纯真 IP： · Example\nDB-IP：暂无记录\nIPtoASN：暂无记录"},
		{"新加坡", "新加坡", "", "", "新加坡\n纯真 IP：新加坡 · 新加坡\nDB-IP：暂无记录\nIPtoASN：暂无记录"},
		{"", "", "SG,,Singapore", "", "SG,,Singapore\n纯真 IP：暂无记录\nDB-IP：SG,,Singapore\nIPtoASN：暂无记录"},
		{"瑞典", "", "", "AS54113", "瑞典\n纯真 IP：瑞典\nDB-IP：暂无记录\nIPtoASN：AS54113"},
		{"", "", "", "AS54113", "\n纯真 IP：暂无记录\nDB-IP：暂无记录\nIPtoASN：AS54113"},
		{"", "", "", "AS1234,Acme - Division", " · Acme - Division\n纯真 IP：暂无记录\nDB-IP：暂无记录\nIPtoASN：AS1234,Acme - Division"},
	} {
		if got := formatLookup(tc.region, tc.company, tc.city, tc.asn); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	var lib Library
	for _, name := range []string{"8.8.8.8", "2606:4700:4700::1111", "example.org"} {
		if got := lib.Lookup(name); got != "" {
			t.Errorf("empty catalog lookup %s = %q", name, got)
		}
	}
}

func TestCityLabel(t *testing.T) {
	for _, tc := range []struct {
		place cityRecord
		want  string
	}{
		{cityRecord{Country: "SG", City: "Singapore"}, "SG,,Singapore"},
		{cityRecord{Country: "SG", Region: "Singapore"}, "SG,Singapore"},
		{cityRecord{Country: "SG"}, "SG"},
		{cityRecord{Country: "US", Region: "California", City: "Los Angeles"}, "US,California,Los Angeles"},
	} {
		if got := cityLabel(tc.place); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestMMDBInvalidDownload(t *testing.T) {
	var lib Library
	dir := t.TempDir()
	path := filepath.Join(dir, city4File)
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	asset := mmdbAsset{
		Name: city4File, Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("new"))),
		URL: "https://example.invalid/file",
	}
	for _, payload := range []string{"bad", "new"} {
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			var body []byte
			switch r.URL.String() {
			case mmdbRelease:
				body, _ = json.Marshal(map[string][]mmdbAsset{"assets": {asset}})
			case asset.URL:
				body = []byte(payload)
			default:
				t.Fatalf("unexpected request: %s", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})}
		if err := lib.mmdb.refresh(t.Context(), client, dir, mmdbRelease); err == nil {
			t.Fatal("accepted invalid database")
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
			t.Fatal("old file lost", err)
		}
		for _, status := range lib.Status().Sources {
			if !status.Failed || status.Version != "" {
				t.Fatalf("wrong status: %+v", status)
			}
		}
	}
}

// Optional integration test with checksum-verified published assets. No actual
// destination is sent to the network and no production data is needed.
func TestOfflineMMDB(t *testing.T) {
	dir := os.Getenv("MMDB_TEST_DIR")
	if dir == "" {
		t.Skip("set MMDB_TEST_DIR to run against published databases")
	}
	var lib Library
	for _, f := range lib.mmdb.files() {
		if err := f.db.load(filepath.Join(dir, f.name), f.name); err != nil {
			t.Fatal(f.name, err)
		}
		t.Cleanup(func() { f.db.replace(nil, "", "") })
	}
	if err := lib.load(filepath.Join(dir, "qqwry.dat")); err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]string{
		"146.75.44.158":        "AS54113,",
		"8.8.8.8":              "AS15169,",
		"2606:4700:4700::1111": "AS13335,",
		"::ffff:146.75.44.158": "AS54113,",
	} {
		got := lib.Lookup(ip)
		if !strings.Contains(got, "DB-IP：") || !strings.Contains(got, "IPtoASN："+want) {
			t.Fatalf("%s: %q", ip, got)
		}
		if ip == "146.75.44.158" || ip == "::ffff:146.75.44.158" {
			if first, _, _ := strings.Cut(got, "\n"); first != "瑞典 · Fastly, Inc." {
				t.Fatalf("%s: compact %q", ip, first)
			}
		}
		t.Logf("%s: %s", ip, got)
	}
	got := lib.Lookup("162.159.140.229")
	region, company := lib.current.Load().lookupFields("162.159.140.229")
	if company == "" || !strings.Contains(company, "CloudFlare节点") {
		t.Fatalf("unexpected QQWry record: %q %q", region, company)
	}
	if first, _, _ := strings.Cut(got, "\n"); first != joinLabel(region, company) {
		t.Fatalf("QQWry label overwritten: %q", got)
	}
	t.Logf("162.159.140.229: %s", got)
	for _, ip := range []string{"192.168.1.1", "::1", "example.org"} {
		if got := lib.Lookup(ip); strings.Contains(got, "DB-IP：") || strings.Contains(got, "IPtoASN：") {
			t.Fatalf("private or domain %s: %q", ip, got)
		}
	}

	// Updating a single source while readers run must not lose lookups.
	data, err := os.ReadFile(filepath.Join(dir, asnFile))
	if err != nil {
		t.Fatal(err)
	}
	a := mmdbAsset{Name: asnFile, Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)), URL: "https://example.invalid/asn"}
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == a.URL {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
		}
		return nil, fmt.Errorf("unexpected URL")
	})}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 2000 {
			if !strings.Contains(lib.Lookup("146.75.44.158"), "IPtoASN：AS54113,") {
				t.Error("lookup lost during update")
				return
			}
		}
	})
	if err := lib.mmdb.asn.install(context.Background(), client, filepath.Join(t.TempDir(), asnFile), a); err != nil {
		t.Error(err)
	}
	wg.Wait()
}
