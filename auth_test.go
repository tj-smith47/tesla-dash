package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLogin(t *testing.T) {
	l := &login{password: "open sesame", lang: func(context.Context) string { return "en" }}
	site := l.guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("inside")) }))
	get := func(path, cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", "session="+cookie)
		}
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/", ""); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=/" {
		t.Errorf("a stranger at the page: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get("/api/now", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("a stranger at the API: %d", rec.Code)
	}
	for _, open := range []string{"/healthz", "/s/abc/"} {
		if rec := get(open, ""); rec.Body.String() != "inside" {
			t.Errorf("%s should stay open", open)
		}
	}
	now := time.Now()
	if rec := get("/", l.sign(now.Add(time.Hour).Unix())); rec.Body.String() != "inside" {
		t.Error("a signed-in visitor is let in")
	}
	for name, cookie := range map[string]string{
		"run out":            l.sign(now.Add(-time.Hour).Unix()),
		"another password":   (&login{password: "other"}).sign(now.Add(time.Hour).Unix()),
		"a later date faked": strings.Replace(l.sign(now.Add(time.Hour).Unix()), ".", "0.", 1),
	} {
		if rec := get("/", cookie); rec.Body.String() == "inside" {
			t.Errorf("a session that has %s is let in", name)
		}
	}
	post := func(password, next string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{"password": {password}, "next": {next}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		return rec
	}
	if rec := post("guess", "/"); rec.Code != http.StatusUnauthorized || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("a wrong password: %d", rec.Code)
	}
	rec := post("open sesame", "//evil.example")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" || !strings.Contains(rec.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Errorf("the right password: %d to %s, cookie %s", rec.Code, rec.Header().Get("Location"), rec.Header().Get("Set-Cookie"))
	}
}
