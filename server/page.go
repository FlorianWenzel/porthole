package main

// A small page for people. Anyone who has the address may send a letter to
// the display. Whoever the display belongs to has a code, and with it reads
// the letters away, chooses the clock face and sets a countdown. Claude and
// scripts use /mcp and /api instead.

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
	// A letter's words: what can be read on a display the size of a coin.
	maxLetter = 64
)

type Page struct {
	Code   string // what people type in
	Title  string
	Lang   string
	Secret string // signs the cookie; the server's token will do
	Store  *Store
	Screen *Screen
	Zone   *time.Location
	// Where the weather comes from; nil: none.
	Weather *Weather
	// The faces offered on the page.
	Faces []string
	// The letters waiting on the display.
	Inbox *Inbox
	// The page's own address ("https://..."). With it the display shows,
	// until someone has come with the code, a QR code that leads here and
	// lets them in.
	URL string

	mu          sync.Mutex
	wrong       int
	closedUntil time.Time
}

// Apply makes the clock look as the settings say.
func (p *Page) Apply() {
	settings := p.Store.Get()
	p.Screen.SetClock(settings.Face, p.Lang, settings.Marks, func(now time.Time) string {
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

// ShowPost puts the oldest waiting letter on the display, or the clock back
// if none waits (and a letter is what is showing).
func (p *Page) ShowPost() {
	if p.URL != "" && !p.Store.Get().Welcomed {
		// Nobody has been here with the code yet: show the way.
		address := strings.TrimPrefix(strings.TrimPrefix(p.URL, "https://"), "http://")
		_ = p.Screen.Show(Card{Kind: "qr", Text: p.URL + "/#" + p.Code, Title: address, Detail: "Code " + p.Code})
		return
	}
	letters := p.Inbox.Letters()
	if len(letters) == 0 {
		if showing := p.Screen.Describe().Showing; showing == "letter" || showing == "qr" {
			p.Screen.Clear()
		}
		return
	}
	first := letters[0]
	_ = p.Screen.Show(Card{Kind: "letter", Text: first.Text, From: first.From, More: len(letters) - 1, Lang: p.Lang})
}

// How long a headline that has just come in is shown.
const bulletinFor = 10 * time.Minute

// Bulletin shows a headline that has just come in, for a while; unless
// that is switched off, or a letter is waiting (letters come first).
func (p *Page) Bulletin(headline string) {
	if settings := p.Store.Get(); settings.NoBulletins || len(p.Inbox.Letters()) > 0 || (p.URL != "" && !settings.Welcomed) {
		return
	}
	_ = p.Screen.Show(Card{Kind: "news", Text: headline, Lang: p.Lang, TTL: bulletinFor.Seconds()})
}

// sender tells one sender of letters from another: their address, as the
// gateway in front of the server reports it.
func sender(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		return strings.TrimSpace(first)
	}
	host, _, _ := strings.Cut(r.RemoteAddr, ":")
	return host
}

// ServeHTTP answers "/" and everything under "/page/". Anyone may open the
// page and send a letter; everything else is for whoever has the code.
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

	// What anyone may do.
	switch route {
	case "GET /page/hello":
		writeJSON(w, http.StatusOK, map[string]any{"title": p.Title, "lang": p.Lang, "inside": p.allowed(r), "letter": maxLetter})
		return
	case "GET /page/preview.png":
		// What a letter will look like on the display, while it is written.
		cut := func(value string, max int) string {
			value = strings.Join(strings.Fields(value), " ")
			if runes := []rune(value); len(runes) > max {
				value = string(runes[:max])
			}
			return value
		}
		words := cut(r.URL.Query().Get("text"), maxLetter)
		if words == "" {
			words = "…"
		}
		frame, err := drawFrame(letterCard(Card{Text: words, From: cut(r.URL.Query().Get("from"), 24), Lang: p.Lang}))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not draw"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(frame.PNG())
		return
	case "POST /page/letter":
		// A field no person fills in: whatever does is not a person.
		if text("website", 10) != "" {
			writeJSON(w, http.StatusOK, map[string]any{"sent": true})
			return
		}
		switch err := p.Inbox.Add(text("from", 24), text("text", maxLetter), sender(r), time.Now()); err {
		case nil:
			p.ShowPost()
			writeJSON(w, http.StatusOK, map[string]any{"sent": true})
		case errNoWords:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty"})
		case errBoxFull:
			writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "full"})
		case errTooMany:
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "slow"})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
		}
		return
	case "POST /page/login":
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
			// They have found the way: the display need not show it any more.
			if !p.Store.Get().Welcomed {
				_, _ = p.Store.Change(func(s *Settings) error { s.Welcomed = true; return nil })
				p.ShowPost()
			}
			writeJSON(w, http.StatusOK, p.state())
		}
		return
	}

	// And what only the code allows.
	if !p.allowed(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "code needed"})
		return
	}
	switch route {
	case "GET /page/state":
	case "POST /page/logout":
		http.SetCookie(w, &http.Cookie{Name: pageCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		writeJSON(w, http.StatusOK, map[string]any{"inside": false})
		return
	case "GET /page/screen.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(p.Screen.Picture())
		return
	case "GET /page/face.png":
		name := r.URL.Query().Get("name")
		if !p.offers(name) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such face"})
			return
		}
		now := time.Now().In(p.Zone)
		var svg string
		if name == "sky" {
			sky := Sky{}
			if p.Weather != nil {
				sky = p.Weather.Sky()
			}
			svg = skyPictures(now, sky, p.Lang, "")[0]
		} else {
			svg = faces[name](now, now.Second(), p.Lang, "", p.Store.Get().Marks)
		}
		frame, err := drawFrame(svg)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not draw"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=30")
		_, _ = w.Write(frame.PNG())
		return
	case "POST /page/read":
		// One letter, or with no id all of them.
		if err := p.Inbox.Read(text("id", 32)); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		p.ShowPost()
	case "POST /page/face":
		name := text("face", 32)
		if !p.offers(name) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such face"})
			return
		}
		if _, err := p.Store.Change(func(s *Settings) error { s.Face = name; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		p.Apply()
	case "POST /page/bulletins":
		on, _ := body["on"].(bool)
		if _, err := p.Store.Change(func(s *Settings) error { s.NoBulletins = !on; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		if !on && p.Screen.Describe().Showing == "news" {
			p.Screen.Clear()
		}
	case "POST /page/marks":
		// "#rrggbb", or nothing for each face's own colour.
		colour := text("colour", 7)
		if colour != "" && colourOf(colour, "") != colour {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a colour"})
			return
		}
		if colour != "" && colour[0] != '#' {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a colour"})
			return
		}
		if _, err := p.Store.Change(func(s *Settings) error { s.Marks = colour; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		p.Apply()
	case "GET /page/places":
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if p.Weather == nil || len(query) < 2 || len(query) > 60 {
			writeJSON(w, http.StatusOK, map[string]any{"places": []Place{}})
			return
		}
		places, err := p.Weather.Places(r.Context(), query, p.Lang)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the search did not answer"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"places": places})
		return
	case "POST /page/place":
		lat, okLat := body["lat"].(float64)
		lon, okLon := body["lon"].(float64)
		place := Place{Name: text("name", 40), Lat: lat, Lon: lon}
		if !okLat || !okLon || place.Name == "" || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not a place"})
			return
		}
		if _, err := p.Store.Change(func(s *Settings) error { s.Place = place; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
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

func (p *Page) offers(face string) bool {
	for _, offered := range p.Faces {
		if offered == face {
			return true
		}
	}
	return false
}

func (p *Page) state() map[string]any {
	settings, described := p.Store.Get(), p.Screen.Describe()
	return map[string]any{
		"title": p.Title, "lang": p.Lang,
		"face": settings.Face, "faces": p.Faces,
		"countdown_label": settings.CountdownLabel, "countdown_date": settings.CountdownDate,
		"place": settings.Place.Name, "marks": settings.Marks, "bulletins": !settings.NoBulletins, "news": news != nil, "letters": p.Inbox.Letters(), "inside": true,
		"showing": described.Showing, "connected": described.Connected > 0,
	}
}
