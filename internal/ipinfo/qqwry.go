// Package ipinfo looks up destination IP addresses in local database snapshots.
package ipinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"sort"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type database struct {
	records, index []byte
	version        string
}

var le = binary.LittleEndian
var errFormat = errors.New("纯真 IP 数据库格式无效")

func offset(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}

func parse(data []byte) (*database, error) {
	if len(data) < 8 {
		return nil, errFormat
	}
	first, last := int(le.Uint32(data)), int(le.Uint32(data[4:]))
	if first < 8 || last < first || last != len(data)-7 || (last-first)%7 != 0 {
		return nil, errFormat
	}
	db := &database{records: data[:first], index: data[first:]}
	var prev uint32
	for i := 0; i < len(db.index); i += 7 {
		entry := db.index[i:]
		start, pos := le.Uint32(entry), offset(entry[4:])
		if (i > 0 && start <= prev) || pos < 8 || pos+4 >= first || le.Uint32(data[pos:]) < start {
			return nil, errFormat
		}
		prev = start
	}
	// The last range contains the release date, even for a manually installed file.
	_, stamp := db.record(offset(data[last+4:]) + 4)
	date, err := time.Parse("2006年1月2日IP数据", stamp)
	if err != nil {
		return nil, errFormat
	}
	db.version = date.Format(time.DateOnly)
	return db, nil
}

// Mode 1 redirects both fields. Mode 2 redirects one field, keeping the
// following field immediately after the three-byte pointer.
func (db *database) record(pos int) (string, string) {
	b := db.records
	if pos+4 <= len(b) && b[pos] == 1 {
		pos = offset(b[pos+1:])
	}
	region, next := db.field(pos)
	company, _ := db.field(next)
	return region, company
}

func (db *database) field(pos int) (string, int) {
	b := db.records
	next := 0
	if pos >= 8 && pos+4 <= len(b) && (b[pos] == 1 || b[pos] == 2) {
		next = pos + 4
		pos = offset(b[pos+1:])
	}
	if pos < 8 || pos >= len(b) {
		return "", next
	}
	n := bytes.IndexByte(b[pos:min(pos+1024, len(b))], 0)
	if n < 0 {
		return "", 0
	}
	if next == 0 {
		next = pos + n + 1
	}
	raw, _ := simplifiedchinese.GBK.NewDecoder().Bytes(b[pos : pos+n])
	s := strings.TrimSpace(string(raw))
	if s == "CZ88.NET" || strings.ContainsRune(s, '�') {
		s = ""
	}
	return s, next
}

func (db *database) lookupFields(name string) (string, string) {
	if db == nil {
		return "", ""
	}
	addr, err := netip.ParseAddr(name)
	if err != nil || !addr.Unmap().Is4() {
		return "", ""
	}
	octets := addr.As4()
	ip := binary.BigEndian.Uint32(octets[:])
	i := sort.Search(len(db.index)/7, func(i int) bool {
		return le.Uint32(db.index[i*7:]) > ip
	}) - 1
	if i < 0 || i == len(db.index)/7-1 {
		return "", ""
	}
	pos := offset(db.index[i*7+4:])
	if ip > le.Uint32(db.records[pos:]) {
		return "", ""
	}
	return db.record(pos + 4)
}

func (db *database) lookup(name string) string {
	region, company := db.lookupFields(name)
	return joinLabel(region, company)
}
