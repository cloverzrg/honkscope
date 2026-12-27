package ipinfo

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Small synthetic ranges with inline, single-field and whole-record pointers.
func fixture(t *testing.T, stamp string) []byte {
	t.Helper()
	data := make([]byte, 8)
	var index []byte
	add := func(start, end uint32) {
		index = le.AppendUint32(index, start)
		index = append(index, byte(len(data)), 0, 0)
		data = le.AppendUint32(data, end)
	}
	write := func(s string) {
		b, err := simplifiedchinese.GBK.NewEncoder().String(s)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, b...)
		data = append(data, 0)
	}
	add(0x01020300, 0x010203fe)
	region := byte(len(data))
	write("浙江杭州")
	company := byte(len(data))
	write("示例公司")
	add(0x02000000, 0x020000ff)
	pair := byte(len(data))
	data = append(data, 2, region, 0, 0, 2, company, 0, 0)
	add(0x03000000, 0x030000ff)
	data = append(data, 1, pair, 0, 0)
	add(0x04000000, 0x040000ff)
	data = append(data, 2, region, 0, 0)
	write("CZ88.NET")
	add(0xffffff00, 0xffffffff)
	write("纯真网络")
	write(stamp + "IP数据")
	le.PutUint32(data, uint32(len(data)))
	le.PutUint32(data[4:], uint32(len(data)+len(index)-7))
	return append(data, index...)
}

func TestLookup(t *testing.T) {
	data := fixture(t, "2026年2月3日")
	db, err := parse(data)
	if err != nil || db.version != "2026-02-03" {
		t.Fatal("invalid version", err)
	}
	for _, ip := range []string{"1.2.3.0", "1.2.3.254", "2.0.0.15", "3.0.0.1", "::ffff:1.2.3.4"} {
		if got := db.lookup(ip); got != "浙江杭州 · 示例公司" {
			t.Errorf("%s: %q", ip, got)
		}
	}
	if got := db.lookup("4.0.0.1"); got != "浙江杭州" {
		t.Errorf("unexpected placeholder: %q", got)
	}
	for _, ip := range []string{"1.2.2.255", "1.2.3.255", "255.255.255.255", "2001:db8::1", "example.org"} {
		if got := db.lookup(ip); got != "" {
			t.Errorf("%s: %q", ip, got)
		}
	}
	for _, n := range []int{0, 7, 8, len(data) - 1} {
		if _, err := parse(data[:n]); err == nil {
			t.Errorf("accepted truncated file at %d", n)
		}
	}
	data[le.Uint32(data)+4] = 255
	if _, err := parse(data); err == nil {
		t.Error("accepted out-of-bounds pointer")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdate(t *testing.T) {
	var lib Library
	path := filepath.Join(t.TempDir(), "qqwry.dat")
	content := fixture(t, "2026年12月23日")
	tag := "20261223"
	asset := content
	downloads := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var body []byte
		switch r.URL.String() {
		case latest:
			body = fmt.Appendf(nil, `{"tag_name":"%s","assets":[{"name":"qqwry.dat","size":%d,"digest":"sha256:%x"}]}`, tag, len(content), sha256.Sum256(content))
		case download + tag + "/qqwry.dat":
			downloads++
			body = asset
		default:
			t.Fatalf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	for range 2 {
		if err := lib.update(t.Context(), client, path); err != nil {
			t.Fatal(err)
		}
	}
	if downloads != 1 || lib.Status().Version != "2026-12-23" {
		t.Fatal("unchanged asset downloaded again or wrong version")
	}
	tag = "20261224"
	for _, bad := range [][]byte{bytes.Repeat([]byte{0}, len(content)), content[:5], content} {
		asset = bad
		if err := lib.update(t.Context(), client, path); err == nil {
			t.Fatal("accepted invalid download or wrong date")
		}
		saved, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(saved, content) || lib.Lookup("1.2.3.4") == "" {
			t.Fatal("old database lost", err)
		}
	}
	content = fixture(t, "2026年12月24日")
	asset = content
	if err := lib.update(t.Context(), client, path); err != nil {
		t.Fatal(err)
	}
	var offline Library
	if err := offline.load(path); err != nil || offline.Status().Version != "2026-12-24" {
		t.Fatal("offline load failed", err)
	}
}
