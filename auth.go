package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sessionLife is how long a login lasts on a device.
const sessionLife = 30 * 24 * time.Hour

// login guards the site with one password (PASSWORD). Shared links and the
// health check stay open: a shared link is its own secret.
type login struct {
	password string
	// lang is the language to ask in.
	lang func(context.Context) string
	// tries makes failed attempts take their turn, one a second, which is
	// all the defence a guessed password needs.
	tries sync.Mutex
}

// sign makes the session cookie's value for a login that ends at expiry. A
// new password makes every earlier session invalid.
func (l *login) sign(expiry int64) string {
	mac := hmac.New(sha256.New, []byte("tesla-dash session "+l.password))
	mac.Write([]byte(strconv.FormatInt(expiry, 10)))
	return strconv.FormatInt(expiry, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

// valid reports whether a cookie value is a session that has not run out.
func (l *login) valid(cookie string, now time.Time) bool {
	expiry, _, _ := strings.Cut(cookie, ".")
	at, err := strconv.ParseInt(expiry, 10, 64)
	return err == nil && at > now.Unix() && hmac.Equal([]byte(cookie), []byte(l.sign(at)))
}

const loginPage = `<!doctype html><html lang="%LANG%"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%SIGNIN%</title>
<style>body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#070d18;color:#e6f0fb;font:16px system-ui,sans-serif}form{display:flex;flex-direction:column;gap:12px;width:min(320px,calc(100vw - 48px))}input,button{height:44px;padding:0 12px;border-radius:8px;border:1px solid #1d3350;background:#0b1422;color:inherit;font:inherit}button{background:#4da3ff;border-color:#4da3ff;color:#041020;font-weight:600}p{margin:0;color:#ffb454}</style>
<form method="post" action="/login"><label for="p">%PASSWORD%</label><input id="p" name="password" type="password" autocomplete="current-password" autofocus required><input type="hidden" name="next" value="%NEXT%"><button>%SIGNIN%</button>%NOTE%</form></html>`

// guard wraps the site. With no password set it changes nothing.
func (l *login) guard(next http.Handler) http.Handler {
	if l.password == "" {
		return next
	}
	page := func(w http.ResponseWriter, r *http.Request, status int, to, note string) {
		lang := l.lang(r.Context())
		if note != "" {
			note = "<p>" + say(note).in(lang) + "</p>"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(strings.NewReplacer("%LANG%", lang, "%SIGNIN%", say("login.title").in(lang), "%PASSWORD%", say("login.password").in(lang), "%NEXT%", html.EscapeString(to), "%NOTE%", note).Replace(loginPage)))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/healthz" || strings.HasPrefix(path, "/s/") {
			next.ServeHTTP(w, r)
			return
		}
		if path == "/login" {
			if r.Method != http.MethodPost {
				page(w, r, http.StatusOK, r.URL.Query().Get("next"), "")
				return
			}
			to := r.PostFormValue("next")
			// Only ever back into this site.
			if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.Contains(to, `\`) {
				to = "/"
			}
			if subtle.ConstantTimeCompare([]byte(r.PostFormValue("password")), []byte(l.password)) != 1 {
				l.tries.Lock()
				time.Sleep(time.Second)
				l.tries.Unlock()
				page(w, r, http.StatusUnauthorized, to, "login.wrong")
				return
			}
			expiry := time.Now().Add(sessionLife)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: l.sign(expiry.Unix()), Path: "/", Expires: expiry, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie("session"); err == nil && l.valid(c.Value, time.Now()) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/tiles/") {
			http.Error(w, say("login.first").in(l.lang(r.Context())), http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/login?next="+path, http.StatusSeeOther)
	})
}
