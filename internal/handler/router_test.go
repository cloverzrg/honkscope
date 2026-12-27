package handler

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/store"
	"github.com/gin-gonic/gin"
)

func TestOfflineDashboard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().Unix() / 5 * 5
	if err = s.Failure("out", now, honk.ErrAuth); err != nil {
		t.Fatal(err)
	}
	r := New(s, Config{Username: "panel", Password: "temporary", Location: time.UTC})
	var session *http.Cookie
	req := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/api/dashboard/"+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		if session != nil {
			request.AddCookie(session)
		}
		r.ServeHTTP(w, request)
		if w.Code != status || strings.Contains(w.Body.String(), "temporary") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	endpoints := []string{"session", "traffic", "rules", "dns", "history", "status", "incidents", "paths", "calendar", "options?field=domain"}
	for _, p := range endpoints {
		req("GET", p, "", 401)
	}
	req("POST", "login", `{"username":"panel","password":"bad"}`, 401)
	w := req("POST", "login", `{"username":"panel","password":"temporary"}`, 200)
	session = w.Result().Cookies()[0]
	if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie flags")
	}
	for _, p := range endpoints {
		req("GET", p, "", 200)
	}
	if body := req("GET", "incidents", "", 200).Body.String(); !strings.Contains(body, honk.ErrAuth.Error()) || !strings.Contains(body, `"Failures":1`) {
		t.Fatalf("missing incident: %s", body)
	}
	if strings.Contains(req("GET", "dns", "", 200).Body.String(), "\"Rows\":null") {
		t.Fatal("empty DNS counters must be an array")
	}
	req("GET", "traffic?from=42", "", 400)
	req("GET", "traffic?device=a&device=b&excludeOut=Direct&group=domain&keyword=VidEO", "", 200)
	req("GET", "traffic?out=Proxy&deviceForDomain=example.org", "", 200)
	req("GET", "traffic?group=domain&expand=example.org&deviceForTarget=files.example.org", "", 200)
	req("GET", "traffic?group=domain&expand=198.51.100.17", "", 400)
	req("GET", "traffic?group=domain&expand=2001:db8::5", "", 400)
	for _, query := range []string{"deviceForDomain=", "deviceForTarget=%00", "deviceForDomain=a&deviceForTarget=b", "deviceForTarget=a&deviceForTarget=b"} {
		req("GET", "traffic?"+query, "", 400)
	}
	for _, path := range []string{"options?field=bad", "paths?metric=invalid", "calendar?group=bad", "traffic?targetPage=-1", "traffic?keyword=%00", "traffic?" + strings.Repeat("out=x&", 65)} {
		req("GET", path, "", 400)
	}
	req("POST", "logout", "{}", 204)
	req("GET", "status", "", 401)
}
