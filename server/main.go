// Porthole's backend. One process that
//   - holds the WebSocket connections of the displays      GET  /device?key=...
//   - gives Claude its tools over MCP (streamable HTTP)    POST /mcp
//   - takes cards from scripts and hooks                   POST /api/show, /api/clear
//   - shows what is on the display                         GET  /api/screen, /api/screen.png
//
// Settings, all from the environment:
//
//				PORTHOLE_TOKEN      what callers of /mcp and /api must present as a bearer token
//				PORTHOLE_DEVICE_KEY what a display must present; built into its firmware
//				PORTHOLE_TIMEZONE   for the clock (default Europe/Berlin)
//			  PORTHOLE_FACE       the clock face to start with (default helm; see faces.go)
//		  PORTHOLE_NEWS       an RSS feed for the face that looks like a newspaper
//		  PORTHOLE_PAPER      that newspaper's name
//		  PORTHOLE_FACES      the faces the page offers, e.g. "sky,gold" (default all)
//				PORTHOLE_LANG       "de" for German dates and page; English otherwise
//				PORTHOLE_PAGE_CODE  if set, a page for people at "/": letters to the
//				                    display, clock face, countdown, behind this code
//	  PORTHOLE_TITLE      the page's heading (default Porthole)
//	  PORTHOLE_URL        the page's own address; with it the display shows a
//	                      QR code that leads there until its owner has come
//				PORTHOLE_DATA       a folder to keep the page's settings in
//				PORT                default 8080
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the container has no time zone files of its own
)

const (
	version0 = "0.2.0"
	// The largest request: an animation of many frames.
	maxBody = 2_500_000
	// A display says "ping" every 25 seconds; one that says nothing for
	// this long has lost its power or its Wi-Fi.
	displayPatience = 90 * time.Second
)

func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type server struct {
	screen    *Screen
	token     string
	deviceKey string
	page      *Page // nil: no page for people
	logf      func(format string, args ...any)
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := r.Method + " " + r.URL.Path
	switch {
	case route == "GET /healthz":
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	case s.page != nil && (r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/page/")):
		s.page.ServeHTTP(w, r)
		return
	case route == "GET /":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "porthole: a round display on a desk that Claude can draw on.\nhttps://github.com/FlorianWenzel/porthole\n")
		return
	case r.URL.Path == "/device":
		s.device(w, r)
		return
	case r.URL.Path != "/mcp" && !strings.HasPrefix(r.URL.Path, "/api/"):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "bearer") || !same(given, s.token) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a bearer token is required"})
		return
	}
	body := func() ([]byte, bool) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeJSON(w, status, map[string]string{"error": "the body could not be read, or is too large"})
			return nil, false
		}
		return data, true
	}
	switch {
	case r.URL.Path == "/mcp":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeJSON(w, http.StatusMethodNotAllowed, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32000, "Method not allowed."}})
			return
		}
		if data, ok := body(); ok {
			serveMCP(s.screen, w, data)
		}
	case route == "POST /api/show":
		data, ok := body()
		if !ok {
			return
		}
		var card Card
		if err := json.Unmarshal(data, &card); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is not a card: " + err.Error()})
			return
		}
		if err := s.screen.Show(card); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, s.screen.Describe())
	case route == "POST /api/clear":
		s.screen.Clear()
		writeJSON(w, http.StatusOK, s.screen.Describe())
	case route == "GET /api/screen":
		writeJSON(w, http.StatusOK, s.screen.Describe())
	case strings.HasPrefix(r.URL.Path, "/api/badge/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		var picture []byte
		if r.Method == http.MethodPut {
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBadgeBytes))
			if err != nil {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "the picture is too large"})
				return
			}
			picture = data
		}
		if err := badges.Set(strings.TrimPrefix(r.URL.Path, "/api/badge/"), picture); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		// Show it at once, on the clock or on a waiting letter.
		s.screen.Refresh()
		if s.page != nil {
			s.page.ShowPost()
		}
		writeJSON(w, http.StatusOK, s.screen.Describe())
	case route == "POST /api/welcome" && s.page != nil:
		// As new: the display shows the way to the page again, until
		// someone comes with the code.
		if _, err := s.page.Store.Change(func(settings *Settings) error { settings.Welcomed = false; return nil }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not keep it"})
			return
		}
		s.page.ShowPost()
		writeJSON(w, http.StatusOK, s.screen.Describe())
	case route == "GET /api/screen.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(s.screen.Picture())
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

// device is a display's connection, for as long as it lasts.
func (s *server) device(w http.ResponseWriter, r *http.Request) {
	if !same(r.URL.Query().Get("key"), s.deviceKey) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		return
	}
	defer conn.Close()
	s.logf("a display connected")
	defer s.logf("a display disconnected")

	var display *Display
	defer func() {
		if display != nil {
			s.screen.Disconnect(display)
		}
	}()
	for {
		op, payload, err := conn.Read(displayPatience)
		if err != nil {
			return
		}
		if op != opText {
			continue
		}
		switch message := string(payload); {
		case message == "ping":
			if conn.Write(opText, []byte("pong")) != nil {
				return
			}
		case message == "ok":
			if display != nil {
				s.screen.Sent(display)
			}
		case strings.HasPrefix(message, "hello"):
			// The display is ready to paint: "hello <version> <capacity>".
			// From version 2 on it says "ok" after each picture; from 3
			// on it can play an animation of up to <capacity> bytes by
			// itself.
			if display != nil {
				continue
			}
			words := strings.Fields(strings.TrimPrefix(message, "hello"))
			version, capacity := 0, 0
			if len(words) > 0 {
				version, _ = strconv.Atoi(words[0])
			}
			if len(words) > 1 && version >= 3 {
				capacity, _ = strconv.Atoi(words[1])
				capacity = max(0, min(capacity, 1<<20))
			}
			display = s.screen.Connect(version >= 2, capacity)
			go func(d *Display) {
				for picture := range d.out {
					for _, message := range picture {
						if conn.Write(opBinary, message) != nil {
							conn.Close() // ends the reading loop above
							return
						}
					}
					if !d.acks {
						s.screen.Sent(d)
					}
				}
			}(display)
		default:
			s.logf("the display says: %.80q", message)
		}
	}
}

func main() {
	token, deviceKey := os.Getenv("PORTHOLE_TOKEN"), os.Getenv("PORTHOLE_DEVICE_KEY")
	if len(token) < 16 || len(deviceKey) < 16 {
		log.Fatal("PORTHOLE_TOKEN and PORTHOLE_DEVICE_KEY must be set, to at least 16 characters each")
	}
	zoneName := os.Getenv("PORTHOLE_TIMEZONE")
	if zoneName == "" {
		zoneName = "Europe/Berlin"
	}
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		log.Fatalf("PORTHOLE_TIMEZONE: %v", err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	screen := NewScreen(zone, time.Now)
	face, lang := os.Getenv("PORTHOLE_FACE"), os.Getenv("PORTHOLE_LANG")
	if face == "" {
		face = "helm"
	}
	if !validFace(face) {
		log.Fatalf("PORTHOLE_FACE: no face called %q; there are %s", face, strings.Join(faceNames, ", "))
	}
	store, err := OpenStore(os.Getenv("PORTHOLE_DATA"), Settings{Face: face, Place: Place{Name: "München", Lat: 48.137, Lon: 11.575}})
	if err != nil {
		log.Fatalf("PORTHOLE_DATA: %v", err)
	}
	title := os.Getenv("PORTHOLE_TITLE")
	if title == "" {
		title = "Porthole"
	}
	// Which faces the page offers: all of them, or those named.
	offered := faceNames
	if list := os.Getenv("PORTHOLE_FACES"); list != "" {
		offered = nil
		for _, name := range strings.Split(list, ",") {
			if name = strings.TrimSpace(name); !validFace(name) {
				log.Fatalf("PORTHOLE_FACES: no face called %q; there are %s", name, strings.Join(faceNames, ", "))
			}
			offered = append(offered, name)
		}
	}
	badges = OpenBadges(os.Getenv("PORTHOLE_DATA"))
	inbox, err := OpenInbox(os.Getenv("PORTHOLE_DATA"))
	if err != nil {
		log.Fatalf("PORTHOLE_DATA: %v", err)
	}
	// The newspaper face: its name, and the feed its headlines come from.
	if name := os.Getenv("PORTHOLE_PAPER"); name != "" {
		paperName = name
	}
	if feed := os.Getenv("PORTHOLE_NEWS"); feed != "" {
		news = &News{Feed: feed, Client: &http.Client{Timeout: 15 * time.Second}}
	}
	weather := NewWeather()
	screen.SkyNow = weather.Sky
	page := &Page{Code: os.Getenv("PORTHOLE_PAGE_CODE"), Title: title, Lang: lang, Secret: token, Store: store, Screen: screen, Zone: zone, Weather: weather, Faces: offered, Inbox: inbox, URL: strings.TrimRight(os.Getenv("PORTHOLE_URL"), "/")}
	page.Apply()
	page.ShowPost()
	if news != nil {
		// A headline that has just come in is shown for a while.
		news.OnNew = page.Bulletin
		go news.Keep(log.Printf)
	}
	// Only a face that shows the sky needs the weather.
	go weather.Keep(func() Place {
		for store.Get().Face != "sky" {
			time.Sleep(5 * time.Second)
		}
		return store.Get().Place
	}, log.Printf, screen.Refresh)
	if page.Code == "" {
		page = nil
	} else if len(page.Code) < 4 {
		log.Fatal("PORTHOLE_PAGE_CODE must have at least 4 characters")
	}
	go func() {
		for range time.Tick(10 * time.Millisecond) {
			screen.Tick()
		}
	}()
	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           &server{screen: screen, token: token, deviceKey: deviceKey, page: page, logf: log.Printf},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("porthole listening on %s", port)
	log.Fatal(httpServer.ListenAndServe())
}
