package honk

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"time"
)

type Values struct{ Down, Up, Connections, Errors int64 }
type Series struct{ Out, Device, Target, Label, Version string }
type Entry struct {
	Series
	Values
	IP                     string
	Active                 int64
	Started                int64
	MissingDown, MissingUp bool
}
type Hour struct {
	At int64
	Values
}
type Frame struct {
	Epoch      string
	Entries    map[string]Entry
	Truncated  bool
	Visibility string
	Hours      []Hour
	Active     int64 `json:",omitempty"` // Global gauge, independent of outbound counters.
}

type counter struct {
	value int64
	set   bool
}

func (n *counter) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), "\"")
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return ErrFormat
	}
	*n = counter{v, true}
	return nil
}

type traffic struct {
	Down *counter `json:"download_bytes"`
	Up   *counter `json:"upload_bytes"`
}

func (t traffic) entry() Entry {
	var e Entry
	if t.Down == nil {
		e.MissingDown = true
	} else {
		e.Down = t.Down.value
	}
	if t.Up == nil {
		e.MissingUp = true
	} else {
		e.Up = t.Up.value
	}
	return e
}

func host(addr string) string {
	if h, _, e := net.SplitHostPort(addr); e == nil {
		return h
	}
	return strings.Trim(addr, "[]")
}

func decode(kind string, b []byte) (Frame, error) {
	f := Frame{Entries: make(map[string]Entry)}
	switch kind {
	case "active":
		var r struct {
			Traffic struct {
				Connections struct {
					Total counter
				}
			}
		}
		if json.Unmarshal(b, &r) != nil || !r.Traffic.Connections.Total.set {
			return f, ErrFormat
		}
		f.Active = r.Traffic.Connections.Total.value
	case "out":
		var r struct {
			Since     string `json:"counter_since"`
			Outbounds []struct {
				traffic
				Name   string
				Active int64   `json:"active_connections"`
				Total  counter `json:"total_connections"`
				Errors counter
			}
		}
		if json.Unmarshal(b, &r) != nil || r.Since == "" || r.Outbounds == nil {
			return f, ErrFormat
		}
		f.Epoch = r.Since
		for _, o := range r.Outbounds {
			if o.Name == "" || o.Down == nil || o.Up == nil || !o.Total.set || !o.Errors.set || o.Active < 0 {
				return f, ErrFormat
			}
			e := o.entry()
			e.Out = o.Name
			e.Connections = o.Total.value
			e.Errors = o.Errors.value
			e.Active = o.Active
			f.Entries[o.Name] = e
		}
	case "flows":
		type conn struct {
			traffic
			ID, Src, Dst, Domain, Outbound string
			MAC                            string `json:"src_mac"`
			Started                        string `json:"started_at"`
		}
		var r struct {
			Instance   string `json:"instance_id"`
			Visibility string
			Truncated  bool
			TCP, UDP   []conn
		}
		if json.Unmarshal(b, &r) != nil || r.Instance == "" || r.TCP == nil || r.UDP == nil {
			return f, ErrFormat
		}
		f.Epoch = r.Instance
		f.Truncated = r.Truncated
		f.Visibility = r.Visibility
		for proto, rows := range map[string][]conn{"tcp": r.TCP, "udp": r.UDP} {
			for _, x := range rows {
				if x.ID == "" {
					return f, ErrFormat
				}
				e := x.entry()
				e.IP = host(x.Src)
				e.Device = strings.ToLower(x.MAC)
				if e.Device == "" || e.Device == "00:00:00:00:00:00" {
					e.Device = e.IP
				}
				if e.Device == "" {
					e.Device = "未知来源"
				}
				e.Target = strings.ToLower(strings.TrimSuffix(x.Domain, "."))
				if e.Target == "" {
					e.Target = host(x.Dst)
				}
				if e.Target == "" {
					e.Target = "未知目标"
				}
				e.Out = x.Outbound
				if e.Out == "" {
					e.Out = "未标明出站"
				}
				if start, err := time.Parse(time.RFC3339Nano, x.Started); err == nil {
					e.Started = start.Unix()
				}
				f.Entries[proto+"\x00"+x.ID+"\x00"+x.Started] = e
			}
		}
	case "rules":
		var r struct {
			Generation string `json:"generation_id"`
			Rules      []struct {
				traffic
				ID                         string `json:"rule_id"`
				Expression, Outbound, Kind string
			}
		}
		if json.Unmarshal(b, &r) != nil || r.Generation == "" || r.Rules == nil {
			return f, ErrFormat
		}
		f.Epoch = r.Generation
		for _, x := range r.Rules {
			if x.ID == "" || x.Down == nil || x.Up == nil {
				return f, ErrFormat
			}
			e := x.entry()
			e.Label = x.Expression
			e.Version = r.Generation
			e.Target = x.ID
			e.Out = x.Outbound
			if x.Kind == "fallback" {
				e.Label = "兜底 · " + x.Expression
			}
			f.Entries[x.ID] = e
		}
	case "dns":
		var r struct {
			Since    string `json:"counter_since"`
			Counters map[string]counter
		}
		if json.Unmarshal(b, &r) != nil || r.Since == "" || len(r.Counters) == 0 {
			return f, ErrFormat
		}
		f.Epoch = r.Since
		for k, v := range r.Counters {
			f.Entries[k] = Entry{Series: Series{Label: k}, Values: Values{Connections: v.value}}
		}
	case "usage":
		var r struct {
			Granularity string
			Buckets     []struct {
				traffic
				Start       time.Time `json:"bucket_start"`
				Connections counter
			}
		}
		if json.Unmarshal(b, &r) != nil || r.Granularity != "hour" || r.Buckets == nil {
			return f, ErrFormat
		}
		for _, h := range r.Buckets {
			if h.Start.IsZero() || h.Down == nil || h.Up == nil || !h.Connections.set {
				return f, ErrFormat
			}
			f.Hours = append(f.Hours, Hour{At: h.Start.Unix(), Values: Values{Down: h.Down.value, Up: h.Up.value, Connections: h.Connections.value}})
		}
	default:
		return f, ErrFormat
	}
	return f, nil
}
