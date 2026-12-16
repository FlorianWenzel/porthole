package main

// Badges: a picture of your own on a clock face (a crest, a monogram), or,
// under the name "seal", on the letters in place of the drawn seal. They
// are not part of this program: each is handed to the running server, which
// keeps it with its settings.
//
//   PUT /api/badge/<face>      the picture (PNG or JPEG) as the body
//   DELETE /api/badge/<face>   takes it away again

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"

	xdraw "golang.org/x/image/draw"
)

const (
	maxBadgeBytes = 8 << 20
	badgeSide     = 200 // kept no larger than this
)

type Badges struct {
	mu   sync.Mutex
	dir  string            // "" keeps them in memory only
	uris map[string]string // face -> data: address of a PNG
}

// OpenBadges reads the badges kept in dir.
func OpenBadges(dir string) *Badges {
	b := &Badges{uris: map[string]string{}}
	if dir == "" {
		return b
	}
	b.dir = filepath.Join(dir, "badges")
	names := []string{"seal"}
	for name := range faces {
		names = append(names, name)
	}
	for _, name := range names {
		if data, err := os.ReadFile(filepath.Join(b.dir, name+".png")); err == nil {
			b.uris[name] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	return b
}

// For gives a face's badge as a data: address, or "".
func (b *Badges) For(face string) string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.uris[face]
}

// Set gives a face a badge from a PNG or JPEG; nil takes it away. The
// picture is made small and kept as a PNG, whatever came in.
func (b *Badges) Set(face string, picture []byte) error {
	if _, ok := faces[face]; !ok && face != "seal" {
		return errors.New("no such face, or one that carries no badge")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if picture == nil {
		delete(b.uris, face)
		if b.dir != "" {
			_ = os.Remove(filepath.Join(b.dir, face+".png"))
		}
		return nil
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(picture))
	if err != nil || config.Width < 16 || config.Height < 16 || config.Width*config.Height > 40_000_000 {
		return errors.New("not a PNG or JPEG picture of a sensible size")
	}
	decoded, _, err := image.Decode(bytes.NewReader(picture))
	if err != nil {
		return errors.New("the picture could not be read")
	}
	// No larger than it will ever be shown, keeping its shape.
	size := decoded.Bounds().Size()
	scale := float64(badgeSide) / float64(max(size.X, size.Y))
	if scale > 1 {
		scale = 1
	}
	small := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(size.X)*scale)), max(1, int(float64(size.Y)*scale))))
	xdraw.CatmullRom.Scale(small, small.Bounds(), decoded, decoded.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, small); err != nil {
		return err
	}
	if b.dir != "" {
		if err := os.MkdirAll(b.dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(b.dir, face+".png"), out.Bytes(), 0o600); err != nil {
			return err
		}
	}
	b.uris[face] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
	return nil
}

// The badges the faces draw; set once at start.
var badges *Badges
