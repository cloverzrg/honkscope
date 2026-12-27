package ipinfo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

const (
	mmdbRelease = "https://api.github.com/repos/sapics/ip-location-db/releases/tags/latest"
	mmdbMaxSize = 128 << 20
	city4File   = "dbip-city-ipv4.mmdb"
	city6File   = "dbip-city-ipv6.mmdb"
	asnFile     = "iptoasn-asn.mmdb"
)

type cityRecord struct {
	Country string `maxminddb:"country_code"`
	Region  string `maxminddb:"state1"`
	City    string `maxminddb:"city"`
}
type asnRecord struct {
	Number uint32 `maxminddb:"autonomous_system_number"`
	Org    string `maxminddb:"autonomous_system_organization"`
}

type mmdbSource struct {
	mu      sync.RWMutex
	reader  *maxminddb.Reader
	digest  string
	version string
	failed  bool
}

type mmdbCatalog struct {
	city4, city6, asn mmdbSource
}
type mmdbFile struct {
	name string
	db   *mmdbSource
}
type SourceStatus struct {
	Name, Version string
	Failed        bool
}

func (c *mmdbCatalog) files() []mmdbFile {
	return []mmdbFile{{city4File, &c.city4}, {city6File, &c.city6}, {asnFile, &c.asn}}
}
func (c *mmdbCatalog) status() []SourceStatus {
	rows := make([]SourceStatus, 0, 3)
	for _, f := range c.files() {
		f.db.mu.RLock()
		rows = append(rows, SourceStatus{f.name, f.db.version, f.db.failed})
		f.db.mu.RUnlock()
	}
	return rows
}
func (d *mmdbSource) setFailed(failed bool) {
	d.mu.Lock()
	d.failed = failed
	d.mu.Unlock()
}
func (d *mmdbSource) lookup(addr netip.Addr, out any) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.reader != nil && d.reader.Lookup(addr).Decode(out) == nil
}
func (d *mmdbSource) replace(reader *maxminddb.Reader, digest, version string) {
	d.mu.Lock()
	old := d.reader
	d.reader, d.digest, d.version = reader, digest, version
	d.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}
func (c *mmdbCatalog) lookup(addr netip.Addr) (city string, asn string) {
	source := &c.city4
	if addr.Is6() {
		source = &c.city6
	}
	var place cityRecord
	if source.lookup(addr, &place) && place.Country != "" {
		city = cityLabel(place)
	}
	var network asnRecord
	if c.asn.lookup(addr, &network) && network.Number != 0 {
		asn = fmt.Sprintf("AS%d", network.Number)
		if org := strings.TrimSpace(network.Org); org != "" {
			asn += "," + org
		}
	}
	return
}

// Preserve the empty province slot when a city is present so the detailed
// display can distinguish province from city.
func cityLabel(place cityRecord) string {
	return strings.TrimRight(strings.Join([]string{place.Country, strings.TrimSpace(place.Region), strings.TrimSpace(place.City)}, ","), ",")
}

// IPtoASN's organization field often includes an uppercase BGP name followed
// by " - " and the human-readable organization. Keep only the latter for the
// compact label, but retain the complete record in the source details.
func asnOrganization(asn string) string {
	_, org, ok := strings.Cut(asn, ",")
	if !ok {
		return ""
	}
	org = strings.TrimSpace(org)
	if name, company, found := strings.Cut(org, " - "); found && name != "" && strings.TrimSpace(company) != "" {
		if strings.IndexFunc(name, func(r rune) bool {
			return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
		}) == -1 {
			return strings.TrimSpace(company)
		}
	}
	return org
}

// Keep the original compact label contract. Each field prefers QQWry; DB-IP
// fills only absent location and IPtoASN fills only absent organization.
// The original source records remain independent in the expanded details.
func formatLookup(region, company, city, asn string) string {
	if region == "" && company == "" && city == "" && asn == "" {
		return ""
	}
	location := region
	if location == "" {
		location = city
	}
	org := company
	if org == "" {
		org = asnOrganization(asn)
	}
	summary := joinLabel(location, org)
	if location == "" && org != "" {
		summary = " · " + org
	}
	source := func(name, value string) string {
		if value == "" {
			value = "暂无记录"
		}
		return name + "：" + value
	}
	qqwry := region
	if company != "" {
		qqwry += " · " + company
	}
	return strings.Join([]string{
		summary,
		source("纯真 IP", qqwry),
		source("DB-IP", city),
		source("IPtoASN", asn),
	}, "\n")
}
func joinLabel(region, company string) string {
	if region == "" {
		return company
	}
	if company == "" || company == region {
		return region
	}
	return region + " · " + company
}
func (l *Library) lookupAll(name string) string {
	addr, err := netip.ParseAddr(name)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	region, company := l.current.Load().lookupFields(name)
	// Keep local and reserved QQWry labels, without adding public-network data.
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || region == "IANA" {
		return joinLabel(region, company)
	}
	city, asn := l.mmdb.lookup(addr)
	return formatLookup(region, company, city, asn)
}

// Validate the actual record fields: the converted DB-IP files have an empty
// metadata description, so maxminddb.Verify is not suitable for these assets.
func openMMDB(path, name string) (*maxminddb.Reader, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, err
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		addr := netip.MustParseAddr(ip)
		if name == city4File && addr.Is6() || name == city6File && addr.Is4() {
			continue
		}
		result := r.Lookup(addr)
		if name == asnFile {
			var record asnRecord
			if result.Decode(&record) == nil && record.Number != 0 {
				continue
			}
		} else {
			var record cityRecord
			if result.Decode(&record) == nil && record.Country != "" {
				continue
			}
		}
		_ = r.Close()
		return nil, fmt.Errorf("无法读取 %s 的 %s 记录", name, ip)
	}
	return r, nil
}
func mmdbVersion(r *maxminddb.Reader) string {
	return time.Unix(int64(r.Metadata.BuildEpoch), 0).UTC().Format(time.DateOnly)
}
func (d *mmdbSource) load(path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > mmdbMaxSize {
		return errors.New("离线 IP 库文件大小无效")
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, mmdbMaxSize+1)); err != nil || n != stat.Size() {
		return errors.New("读取离线 IP 库失败")
	}
	r, err := openMMDB(path, name)
	if err != nil {
		return err
	}
	d.replace(r, fmt.Sprintf("sha256:%x", h.Sum(nil)), mmdbVersion(r))
	return nil
}

type mmdbAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	URL    string `json:"browser_download_url"`
}

func mmdbGet(ctx context.Context, client *http.Client, endpoint string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			return nil, u.Err
		}
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
func (c *mmdbCatalog) refresh(ctx context.Context, client *http.Client, dir, endpoint string) error {
	body, err := mmdbGet(ctx, client, endpoint)
	if err != nil {
		for _, f := range c.files() {
			f.db.setFailed(true)
		}
		return err
	}
	defer body.Close()
	var release struct {
		Assets []mmdbAsset `json:"assets"`
	}
	if err = json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&release); err != nil {
		for _, f := range c.files() {
			f.db.setFailed(true)
		}
		return err
	}
	assets := make(map[string]mmdbAsset)
	for _, a := range release.Assets {
		assets[a.Name] = a
	}
	var failures []error
	for _, f := range c.files() {
		path := filepath.Join(dir, f.name)
		a, ok := assets[f.name]
		if !ok || a.Size <= 0 || a.Size > mmdbMaxSize || len(a.Digest) != 71 || !strings.HasPrefix(a.Digest, "sha256:") || a.URL == "" {
			err = errors.New("发布信息缺失或无效")
		} else {
			f.db.mu.RLock()
			unchanged := f.db.reader != nil && f.db.digest == a.Digest
			f.db.mu.RUnlock()
			stat, statErr := os.Stat(path)
			if unchanged && statErr == nil && stat.Mode().IsRegular() && stat.Size() == a.Size {
				err = nil
			} else {
				err = f.db.install(ctx, client, path, a)
			}
		}
		f.db.setFailed(err != nil)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", f.name, err))
		}
	}
	return errors.Join(failures...)
}
func (d *mmdbSource) install(ctx context.Context, client *http.Client, path string, a mmdbAsset) error {
	body, err := mmdbGet(ctx, client, a.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.CreateTemp(filepath.Dir(path), ".mmdb-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, a.Size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n != a.Size || fmt.Sprintf("sha256:%x", h.Sum(nil)) != a.Digest {
		return errors.New("大小或 SHA-256 校验失败")
	}
	reader, err := openMMDB(f.Name(), a.Name)
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		_ = reader.Close()
		return err
	}
	d.replace(reader, a.Digest, mmdbVersion(reader))
	return nil
}

// RunMMDB is independent of the QQWry updater. Each validated file can be
// loaded or updated independently; a failed source never discards its old data.
func (l *Library) RunMMDB(ctx context.Context, dir string) {
	for _, f := range l.mmdb.files() {
		if err := f.db.load(filepath.Join(dir, f.name), f.name); err != nil && !errors.Is(err, os.ErrNotExist) {
			f.db.setFailed(true)
			log.Printf("读取 %s 失败: %v", f.name, err)
		}
		defer f.db.replace(nil, "", "")
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	for ctx.Err() == nil {
		err := l.mmdb.refresh(ctx, client, dir, mmdbRelease)
		delay := 24 * time.Hour
		if err != nil && ctx.Err() == nil {
			log.Printf("检查补充 IP 库失败，1 小时后重试: %v", err)
			delay = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
