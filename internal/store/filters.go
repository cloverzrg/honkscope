package store

import (
	"context"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Exact targets and registrable domains retain their meaning when the display changes.
type Terms struct {
	Out, Device, Target, Domain, Keyword []string
}
type Filters struct {
	Include, Exclude Terms
	Group            bool
}

func (t Terms) empty() bool {
	return len(t.Out)+len(t.Device)+len(t.Target)+len(t.Domain)+len(t.Keyword) == 0
}

func (f Filters) Active() bool { return !f.Include.empty() || !f.Exclude.empty() }

func (q Query) filters() Filters {
	f := q.Filters
	// Single selections from the existing traffic query.
	if q.Out != "" {
		f.Include.Out = []string{q.Out}
	}
	if q.Device != "" {
		f.Include.Device = []string{q.Device}
	}
	if q.Target != "" {
		f.Include.Target = []string{q.Target}
	}
	return f
}

// Unknown suffixes (notably internal DNS names) must not merge unrelated hosts.
func mainDomain(host string) string {
	if !strings.Contains(host, ".") {
		return host
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return host
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return host
	}
	suffix, icann := publicsuffix.PublicSuffix(ascii)
	if !icann && !strings.Contains(suffix, ".") {
		return host
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(ascii)
	if err != nil {
		return host
	}
	if unicode, err := idna.Lookup.ToUnicode(domain); err == nil {
		return unicode
	}
	return domain
}

func allowed(v string, include, exclude []string) bool {
	return !slices.Contains(exclude, v) && (len(include) == 0 || slices.Contains(include, v))
}
func containsAny(target string, words []string) bool {
	target = strings.ToLower(target)
	for _, word := range words {
		if strings.Contains(target, word) {
			return true
		}
	}
	return false
}

type pathKey struct{ Device, Out, Target string }

// Match before coalescing hosts. A keyword may select only one host in a domain.
func (f Filters) match(k pathKey) (display string, device, target bool) {
	in, ex := f.Include, f.Exclude
	domain := k.Target
	if f.Group || len(in.Domain)+len(ex.Domain) > 0 {
		domain = mainDomain(k.Target)
	}
	display = k.Target
	if f.Group {
		display = domain
	}
	device = allowed(k.Device, in.Device, ex.Device)
	target = !slices.Contains(ex.Target, k.Target) && !slices.Contains(ex.Domain, domain) &&
		(len(in.Target)+len(in.Domain) == 0 || slices.Contains(in.Target, k.Target) || slices.Contains(in.Domain, domain)) &&
		!containsAny(k.Target, ex.Keyword) && (len(in.Keyword) == 0 || containsAny(k.Target, in.Keyword))
	return
}

func (f Filters) outbound(v string) bool { return allowed(v, f.Include.Out, f.Exclude.Out) }

type Option struct {
	Name string
	IP   string `json:",omitempty"`
}

// Offer distinct values from retained series even on the calendar and flow views.
// Only the selected dimension and a bounded result leave the server.
func (s *Store) Options(ctx context.Context, field, search string) ([]Option, error) {
	const limit = 50
	result := []Option{}
	db := s.db.WithContext(ctx)
	search = strings.ToLower(search)
	if field == "device" {
		// last_used is a minute bucket. Look up the IP by the full metric key
		// rather than scanning minute traffic for every device search.
		err := db.Raw(`WITH latest AS (
   SELECT device,id,MAX(last_used) ts FROM series WHERE kind='flows' GROUP BY device
  ) SELECT device name, COALESCE(m.ip,'') ip FROM latest l
   LEFT JOIN metric m ON m.kind='flows' AND m.res=60 AND m.ts=l.ts AND m.sid=l.id
   WHERE instr(lower(device),?)>0 OR instr(lower(m.ip),?)>0
   ORDER BY device LIMIT ?`, search, search, limit).Scan(&result).Error
		return result, err
	}
	column := map[string]string{"target": "target", "domain": "target", "out": "outbound"}[field]

	if column == "" {
		return result, nil
	}
	kinds := []string{"flows"}
	if field == "out" {
		kinds = append(kinds, "out")
	}
	asciiSearch := search
	if ascii, err := idna.Lookup.ToASCII(search); err == nil {
		asciiSearch = strings.ToLower(ascii)
	}
	rows, err := db.Raw("SELECT DISTINCT "+column+" FROM series WHERE kind IN ? AND (instr(lower("+column+"),?)>0 OR instr(lower("+column+"),?)>0) ORDER BY 1", kinds, search, asciiSearch).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for len(result) < limit && rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		if field == "domain" {
			v = mainDomain(v)
			folded, asciiName := strings.ToLower(v), strings.ToLower(v)
			if ascii, err := idna.Lookup.ToASCII(v); err == nil {
				asciiName = strings.ToLower(ascii)
			}
			matched := strings.Contains(folded, search) || strings.Contains(folded, asciiSearch) ||
				strings.Contains(asciiName, search) || strings.Contains(asciiName, asciiSearch)
			if !matched || slices.Contains(result, Option{Name: v}) {
				continue
			}
		}
		result = append(result, Option{Name: v})
	}
	return result, rows.Err()
}
