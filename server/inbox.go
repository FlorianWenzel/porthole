package main

// Letters waiting on the display. Anyone may send one; each stays until
// whoever the display belongs to has marked it read, the oldest showing
// first. Kept in a file, so that none is lost over a restart.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	inboxHolds = 30 // letters; then the box is full
	// How many letters one sender, and everyone together, may send.
	lettersEach  = 5
	lettersAll   = 60
	lettersEvery = time.Hour
)

type Letter struct {
	ID   string    `json:"id"`
	From string    `json:"from"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

var (
	errBoxFull = errors.New("the letter box is full")
	errTooMany = errors.New("too many letters for now")
	errNoWords = errors.New("a letter needs words")
)

type Inbox struct {
	mu      sync.Mutex
	path    string // "" keeps the letters in memory only
	letters []Letter
	// When letters came, by who sent them and for everyone ("").
	sent map[string][]time.Time
}

func OpenInbox(dir string) (*Inbox, error) {
	box := &Inbox{sent: map[string][]time.Time{}}
	if dir == "" {
		return box, nil
	}
	box.path = filepath.Join(dir, "letters.json")
	data, err := os.ReadFile(box.path)
	if errors.Is(err, os.ErrNotExist) {
		return box, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &box.letters); err != nil {
		return nil, err
	}
	return box, nil
}

func (b *Inbox) keep() error {
	if b.path == "" {
		return nil
	}
	data, _ := json.MarshalIndent(b.letters, "", "  ")
	beside := b.path + ".new"
	if err := os.WriteFile(beside, data, 0o600); err != nil {
		return err
	}
	return os.Rename(beside, b.path)
}

// allowed counts a letter against a sender's and everyone's allowance.
func (b *Inbox) allowed(sender string, now time.Time) bool {
	recent := func(who string) []time.Time {
		kept := b.sent[who][:0]
		for _, at := range b.sent[who] {
			if now.Sub(at) < lettersEvery {
				kept = append(kept, at)
			}
		}
		b.sent[who] = kept
		return kept
	}
	if len(recent("")) >= lettersAll || len(recent("from "+sender)) >= lettersEach {
		return false
	}
	b.sent[""] = append(b.sent[""], now)
	b.sent["from "+sender] = append(b.sent["from "+sender], now)
	// Senders long gone are forgotten.
	if len(b.sent) > 2000 {
		for who, times := range b.sent {
			if len(times) == 0 || now.Sub(times[len(times)-1]) >= lettersEvery {
				delete(b.sent, who)
			}
		}
	}
	return true
}

// Add puts a letter in the box. `sender` is whatever tells one sender from
// another (their address on the network).
func (b *Inbox) Add(from, text, sender string, now time.Time) error {
	from, text = strings.Join(strings.Fields(from), " "), strings.Join(strings.Fields(text), " ")
	if text == "" {
		return errNoWords
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.letters) >= inboxHolds {
		return errBoxFull
	}
	if !b.allowed(sender, now) {
		return errTooMany
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	b.letters = append(b.letters, Letter{ID: hex.EncodeToString(id), From: from, Text: text, At: now.UTC()})
	return b.keep()
}

// Read takes a letter out of the box ("" takes them all).
func (b *Inbox) Read(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := b.letters[:0]
	for _, letter := range b.letters {
		if id != "" && letter.ID != id {
			kept = append(kept, letter)
		}
	}
	b.letters = kept
	return b.keep()
}

// Letters gives what is in the box, oldest first.
func (b *Inbox) Letters() []Letter {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Letter{}, b.letters...)
}
