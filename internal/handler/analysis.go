package handler

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cloverzrg/honkscope/internal/store"
)

func validTerm(v string) bool {
	return strings.TrimSpace(v) != "" && utf8.ValidString(v) && len(v) <= 512 && !strings.ContainsAny(v, "\x00\r\n")
}

func parseFilters(v url.Values) (store.Filters, bool) {
	f := store.Filters{Group: v.Get("group") == "domain"}
	if !slices.Contains([]string{"", "host", "domain"}, v.Get("group")) {
		return f, false
	}
	total := 0
	for _, item := range []struct {
		key  string
		dest *[]string
	}{
		{"out", &f.Include.Out}, {"excludeOut", &f.Exclude.Out},
		{"device", &f.Include.Device}, {"excludeDevice", &f.Exclude.Device},
		{"target", &f.Include.Target}, {"excludeTarget", &f.Exclude.Target},
		{"domain", &f.Include.Domain}, {"excludeDomain", &f.Exclude.Domain},
		{"keyword", &f.Include.Keyword}, {"excludeKeyword", &f.Exclude.Keyword},
	} {
		for _, term := range v[item.key] {
			// Older clients send a single empty value for unselected fields.
			if term == "" && len(v[item.key]) == 1 {
				continue
			}
			total++
			if total > 64 || !validTerm(term) {
				return f, false
			}
			if item.key == "keyword" || item.key == "excludeKeyword" {
				term = strings.ToLower(strings.TrimSpace(term))
			}
			if !slices.Contains(*item.dest, term) {
				*item.dest = append(*item.dest, term)
			}
		}
	}
	return f, true
}

func pageNumber(s string) (int, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}
