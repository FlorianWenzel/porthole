package main

// What is set on the page and has to outlast a restart: which clock face,
// and what is counted down to. Kept as one small JSON file.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Settings struct {
	Face string `json:"face"`
	// What is counted down to under the clock: a name and a day
	// ("2026-12-24"); no day, no countdown.
	CountdownLabel string `json:"countdown_label"`
	CountdownDate  string `json:"countdown_date"`
	// A colour for the marks that count the seconds ("#rrggbb"); "": each
	// face's own.
	Marks string `json:"marks"`
	// Whoever the display belongs to has been on the page with the code.
	// Until then the display shows them the way there.
	Welcomed bool `json:"welcomed"`
	// Do not show headlines as they come in.
	NoBulletins bool `json:"no_bulletins"`
	// Whose sky the enchanted ceiling shows.
	Place Place `json:"place"`
}

type Store struct {
	mu   sync.Mutex
	path string // "" keeps the settings in memory only
	now  Settings
}

// OpenStore reads the settings kept in dir (or starts with `first` if
// there are none yet). With no dir they are not kept.
func OpenStore(dir string, first Settings) (*Store, error) {
	store := &Store{now: first}
	if dir == "" {
		return store, nil
	}
	store.path = filepath.Join(dir, "settings.json")
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	var kept Settings
	if err := json.Unmarshal(data, &kept); err != nil {
		return nil, fmt.Errorf("%s: %v", store.path, err)
	}
	if !validFace(kept.Face) {
		kept.Face = first.Face
	}
	if kept.Place.Name == "" {
		kept.Place = first.Place
	}
	store.now = kept
	return store, nil
}

func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

// Change applies a change and keeps the result. The change may refuse.
func (s *Store) Change(change func(*Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.now
	if err := change(&next); err != nil {
		return s.now, err
	}
	if s.path != "" {
		data, _ := json.MarshalIndent(next, "", "  ")
		// Written beside and moved into place, so a crash leaves the old
		// file or the new, never half of one.
		beside := s.path + ".new"
		if err := os.WriteFile(beside, data, 0o600); err != nil {
			return s.now, err
		}
		if err := os.Rename(beside, s.path); err != nil {
			return s.now, err
		}
	}
	s.now = next
	return next, nil
}

// countdownNote is the line under the clock: how many days are left.
func countdownNote(settings Settings, lang string, now time.Time) string {
	day, err := time.ParseInLocation("2006-01-02", settings.CountdownDate, now.Location())
	if err != nil {
		return ""
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := int(math.Round(day.Sub(today).Hours() / 24)) // a day may have 23 or 25 hours
	label := strings.TrimSpace(settings.CountdownLabel)
	switch {
	case days < 0:
		return ""
	case lang == "de" && days == 0:
		return strings.TrimSpace("heute: " + label)
	case lang == "de" && days == 1:
		return strings.TrimSpace("noch 1 Tag bis " + label)
	case lang == "de":
		return strings.TrimSpace(fmt.Sprintf("noch %d Tage bis %s", days, label))
	case days == 0:
		return strings.TrimSpace("today: " + label)
	case days == 1:
		return strings.TrimSpace("1 day to " + label)
	}
	return strings.TrimSpace(fmt.Sprintf("%d days to %s", days, label))
}
