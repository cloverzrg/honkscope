// Package honk implements the read-only subset of the honk API used by HonkScope.
package honk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Job struct {
	Kind    string
	Seconds int64
	Path    string
}

var Jobs = []Job{
	{"out", 5, "runtime/outbounds"},
	{"flows", 5, "connections?limit=1000&detail=full"},
	{"rules", 30, "rules"},
	{"dns", 60, "x-honk/dns/stats"},
	{"usage", 300, "x-honk/runtime/usage?granularity=hour&days=90"},
	{"active", 5, "runtime"},
}

var ErrUnsupported = errors.New("接口不支持")
var ErrAuth = errors.New("honk 认证失败")
var ErrFormat = errors.New("honk 响应格式异常")

type Client struct {
	http        *http.Client
	base        string
	credentials []byte
	mu          sync.Mutex
	token       string
	retry       time.Time
	loginErr    error
}

func New(raw, username, password string) (*Client, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("请配置 HONK_URL 为有效的 HTTP(S) 地址")
	}
	if username == "" || password == "" {
		return nil, errors.New("请配置 HONK_USERNAME 和 HONK_PASSWORD")
	}
	data, _ := json.Marshal(map[string]string{"username": username, "password": password})
	return &Client{base: strings.TrimRight(raw, "/") + "/api/v1/", credentials: data, http: &http.Client{
		Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) request(ctx context.Context, path, token string) ([]byte, error) {
	method := http.MethodGet
	var body io.Reader
	if path == "auth/login" {
		method = http.MethodPost
		body = bytes.NewReader(c.credentials)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, errors.New("请求地址无效")
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("请求超时")
		}
		return nil, errors.New("无法连接 honk，请检查网络或证书")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return nil, ErrAuth
	case 404, 405, 501:
		return nil, ErrUnsupported
	case 200:
	default:
		return nil, fmt.Errorf("honk HTTP %d", res.StatusCode)
	}
	const maxBody = 32 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(b) > maxBody {
		return nil, errors.New("响应过大或读取失败")
	}
	return b, nil
}

// All jobs share one login. A late 401 must not invalidate a newer session.
func (c *Client) authenticate(ctx context.Context, rejected string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.token != rejected {
		return c.token, nil
	}
	if time.Now().Before(c.retry) {
		return "", c.loginErr
	}
	c.token = ""
	b, err := c.request(ctx, "auth/login", "")
	var session struct {
		Token string `json:"token"`
	}
	if err == nil && (json.Unmarshal(b, &session) != nil || session.Token == "") {
		err = ErrFormat
	}
	if err != nil {
		c.loginErr = fmt.Errorf("登录失败 · %w", err)
		c.retry = time.Now().Add(5 * time.Second)
		if errors.Is(err, ErrAuth) {
			c.retry = time.Now().Add(time.Minute)
		}
		return "", c.loginErr
	}
	c.token = session.Token
	return c.token, nil
}

func (c *Client) Fetch(ctx context.Context, j Job) (Frame, error) {
	var token string
	var err error
	for range 2 {
		token, err = c.authenticate(ctx, token)
		if err != nil {
			return Frame{}, err
		}
		b, e := c.request(ctx, j.Path, token)
		if errors.Is(e, ErrAuth) {
			continue
		}
		if e != nil {
			return Frame{}, e
		}
		return decode(j.Kind, b)
	}
	return Frame{}, ErrAuth
}
