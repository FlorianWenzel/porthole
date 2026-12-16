package main

// A small page for people: send a letter to the display, choose its clock
// face, set a countdown. Behind a short code, for those who are given the
// address; Claude and scripts use /mcp and /api instead.

import (
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed page.html
var pageHTML string

const (
	pageCookie = "porthole_page"
	// After this many wrong codes the page takes no more for a while.
	wrongCodes  = 8
	closedFor   = 15 * time.Minute
	maxPageBody = 4096
)

type Page struct {
	Code   string // what people type in
	Title  string
	Lang   string
	Secret string // signs the cookie; the server's token will do
	Store  *Store
	Screen *Screen
	Zone   *time.Location

	mu          sync.Mutex
	wrong       int
	closedUntil time.Time
}

// Apply makes the clock look as the settings say.
func (p *Page) Apply() {
	settings := p.Store.Get()
	p.Screen.SetClock(settings.Face, p.Lang, func(now time.Time) string {
		return countdownNote(p.Store.Get(), p.Lang, now.In(p.Zone))
	})
}

func (p *Page) pass() string {
	mac := hmac.New(sha256.New, []byte(p.Secret))
	mac.Write([]byte("porthole page " + p.Code))
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *Page) allowed(r *http.Request) bool {
	cookie, err := r.Cookie(pageCookie)
	return err == nil && same(cookie.Value, p.pass())
}

// ServeHTTP answers "/" and everything under "/page/".
func (p *Page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := r.Method + " " + r.URL.Path
	if route == "GET /" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, pageHTML)
		return
	}
	var body map[string]any
	if r.Method == http.MethodPost {
		// Only what the page itself sends: a form on another site cannot
		// send JSON without asking first.
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "JSON only"})
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPageBody))
		if err != nil || json.Unmarshal(data, &body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not understood"})
			return
		}
	}
	text := func(name string, max int) string {
		value, _ := body[name].(string)
		value = strings.TrimSpace(value)
		if runes := []rune(value); len(runes) > max {
			value = string(runes[:max])
		}
		return value
	}

	if route == "POST /page/login" {
		p.mu.Lock()
		closed := time.Now().Before(p.closedUntil)
		right := !closed && same(text("code", 64), p.Code)
		if !closed && !right {
			if p.wrong++; p.wrong >= wrongCodes {
				p.wrong, p.closedUntil = 0, time.Now().Add(closedFor)
			}
		}
		if right {
			p.wrong = 0
		}
		p.mu.Unlock()
		switch {
		case closed:
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "closed"})
		case !right:
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "wrong"})
		default:
			http.SetCookie(w, &http.Cookie{Name: pageCookie, Value: p.pass(), Path: "/", MaxAge: 365 * 24 * 3600,
				HttpOnly: true, Secure: r.Header.Get("X-Forwarded-Proto") == "https" || r.TLS != nil, SameSite: http.SameSiteStrictMode})
			writeJSON(w, http.StatusOK, p.state())
		}
		return
	}
	if !p.allowed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "code needed", "title": p.Title, "lang": p.Lang})
		return
	}

	switch route {
	case "GET /page/state":
	case "GET /page/screen.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(p.Screen.Picture())
		return
	case "GET /page/face.png":
		face, ok := faces[r.URL.Query().Get("name")]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such face"})
			return
		}
		now := time.Now().In(p.Zone)
		frame, err := drawFrame(face(now, now.Second(), p.Lang, ""))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not draw"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=30")
		_, _ = w.Write(frame.PNG())
		return
	case "POST /page/letter":
		minutes, _ := body["minutes"].(float64)
		if minutes < 1 || minutes > 720 {
			minutes = 30
		}
		card := Card{Kind: "letter", Text: text("text", 140), From: text("from", 24), TTL: minutes * 60}
		if err := p.Screen.Show(card); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "POST /page/clear":
		p.Screen.Clear()
	case "POST /page/face":
		name := text("face", 32)
		if _, ok := faces[name]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such face"})
			return
		}
		if _, err := p.Store.Change(func(s *Settings) error { s.Face = name; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		p.Apply()
	case "POST /page/countdown":
		label, date := text("label", 20), text("date", 10)
		if date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a date"})
				return
			}
		}
		if _, err := p.Store.Change(func(s *Settings) error { s.CountdownLabel, s.CountdownDate = label, date; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		p.Apply()
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, p.state())
}

func (p *Page) state() map[string]any {
	settings, described := p.Store.Get(), p.Screen.Describe()
	return map[string]any{
		"title": p.Title, "lang": p.Lang,
		"face": settings.Face, "faces": faceNames,
		"countdown_label": settings.CountdownLabel, "countdown_date": settings.CountdownDate,
		"showing": described.Showing, "connected": described.Connected > 0,
	}
}
