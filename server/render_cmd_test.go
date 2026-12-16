package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"
)

// Renders the SVG named in PORTHOLE_SVG to the PNG named in PORTHOLE_PNG;
// for looking at what the renderer makes of a file. Skipped otherwise.
func TestRenderFile(t *testing.T) {
	in, out := os.Getenv("PORTHOLE_SVG"), os.Getenv("PORTHOLE_PNG")
	if in == "" || out == "" {
		t.Skip("no file named")
	}
	source, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	picture, err := RenderSVG(string(source))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, picture); err != nil {
		t.Fatal(err)
	}
}

// Writes all the cards side by side to the PNG named in PORTHOLE_SHEET; this
// is how docs/cards.png is made. Skipped otherwise.
func TestCardSheet(t *testing.T) {
	out := os.Getenv("PORTHOLE_SHEET")
	if out == "" {
		t.Skip("no file named")
	}
	now := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	svgs := []string{helmFace(now, 34, "", "", "")}
	for _, card := range []Card{
		{Kind: "status", State: "working", Title: "Running tests", Detail: "42 of 310 done", step: 1},
		{Kind: "status", State: "waiting", Title: "Your turn", Detail: "Permission needed to push to main"},
		{Kind: "status", State: "done", Title: "Deployed"},
		{Kind: "status", State: "error", Title: "Build failed", Detail: "2 type errors in net.rs"},
		{Kind: "value", Value: 12.0, Label: "open PRs", Unit: "novyra"},
		{Kind: "value", Value: "21.5°", Label: "Munich", Color: "amber"},
		{Kind: "progress", Percent: 62, Label: "deploying ghost"},
		{Kind: "text", Text: "Lunch at twelve with the whole team"},
	} {
		svg, err := svgFor(card)
		if card.step != 0 {
			svg = statusCard(card)
		}
		if err != nil {
			t.Fatal(err)
		}
		svgs = append(svgs, svg)
	}
	svgs = append(svgs, timerCard(Card{Seconds: 1500, left: 1124, Label: "Focus"}))
	const columns, cell = 5, 250
	sheet := image.NewRGBA(image.Rect(0, 0, columns*cell+5, (len(svgs)+columns-1)/columns*cell+5))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x44, 0x44, 0x44, 255}), image.Point{}, draw.Src)
	for i, svg := range svgs {
		picture, err := RenderSVG(svg)
		if err != nil {
			t.Fatal(err)
		}
		corner := image.Pt(i%columns*cell+5, i/columns*cell+5)
		for y := 0; y < Side; y++ {
			for x := 0; x < Side; x++ {
				if inside[y*Side+x] {
					sheet.Set(corner.X+x, corner.Y+y, picture.At(x, y))
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, sheet); err != nil {
		t.Fatal(err)
	}
}

// Writes all the clock faces side by side to the PNG named in
// PORTHOLE_FACES. Skipped otherwise.
func TestFaceSheet(t *testing.T) {
	out := os.Getenv("PORTHOLE_FACES")
	if out == "" {
		t.Skip("no file named")
	}
	now := time.Date(2026, 12, 16, 20, 47, 38, 0, time.UTC)
	const cell = 250
	sheet := image.NewRGBA(image.Rect(0, 0, len(faceNames)*cell+5, cell+5))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x44, 0x44, 0x44, 255}), image.Point{}, draw.Src)
	for i, name := range faceNames {
		note := ""
		if name == "parchment" || name == "snitch" {
			note = "noch 12 Tage bis Geburtstag"
		}
		svg := ""
		if name == "sky" {
			svg = skyPictures(now, Sky{Known: true, Code: 1, Temperature: 3, Clouds: 0.2, Sunrise: now.Add(-13 * time.Hour), Sunset: now.Add(-4 * time.Hour)}, "de", note)[0]
		} else {
			svg = faces[name](now, 38, "de", note, "")
		}
		picture, err := RenderSVG(svg)
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < Side; y++ {
			for x := 0; x < Side; x++ {
				if inside[y*Side+x] {
					sheet.Set(i*cell+5+x, 5+y, picture.At(x, y))
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, sheet); err != nil {
		t.Fatal(err)
	}
}

// Writes the enchanted ceiling under several skies to the PNG named in
// PORTHOLE_SKIES. Skipped otherwise.
func TestSkySheet(t *testing.T) {
	out := os.Getenv("PORTHOLE_SKIES")
	if out == "" {
		t.Skip("no file named")
	}
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 24, hour, minute, 0, 0, time.UTC) }
	rise, set := at(8, 0), at(16, 25)
	skies := []struct {
		now time.Time
		sky Sky
	}{
		{at(22, 30), Sky{Known: true, Code: 0, Temperature: -3, Clouds: 0.05, Sunrise: rise, Sunset: set}},
		{at(12, 10), Sky{Known: true, Code: 1, Day: true, Temperature: 4, Clouds: 0.2, Sunrise: rise, Sunset: set}},
		{at(16, 20), Sky{Known: true, Code: 2, Day: true, Temperature: 2, Clouds: 0.35, Sunrise: rise, Sunset: set}},
		{at(14, 0), Sky{Known: true, Code: 3, Day: true, Temperature: 6, Clouds: 1, Sunrise: rise, Sunset: set}},
		{at(19, 45), Sky{Known: true, Code: 63, Temperature: 5, Clouds: 0.95, Sunrise: rise, Sunset: set}},
		{at(10, 30), Sky{Known: true, Code: 73, Day: true, Temperature: -1, Clouds: 0.9, Sunrise: rise, Sunset: set}},
		{at(23, 5), Sky{Known: true, Code: 71, Temperature: -4, Clouds: 0.6, Sunrise: rise, Sunset: set}},
		{at(18, 0), Sky{Known: true, Code: 95, Temperature: 11, Clouds: 1, Sunrise: rise, Sunset: set}},
	}
	const cell = 250
	sheet := image.NewRGBA(image.Rect(0, 0, 4*cell+5, 2*cell+5))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x44, 0x44, 0x44, 255}), image.Point{}, draw.Src)
	for i, s := range skies {
		pictures := skyPictures(s.now, s.sky, "de", "")
		frames := make([]*Frame, len(pictures))
		for k, svg := range pictures {
			frames[k] = mustDraw(svg)
		}
		t.Logf("sky %d: a loop of %d bytes", i, len(newProgramme(frames, time.Second/skyFPS, true).steps))
		picture := frames[3].picture
		for y := 0; y < Side; y++ {
			for x := 0; x < Side; x++ {
				if inside[y*Side+x] {
					sheet.Set(i%4*cell+5+x, i/4*cell+5+y, picture.At(x, y))
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, sheet); err != nil {
		t.Fatal(err)
	}
}

// Writes the four faces in strong colours with the badges found in the
// folder named in PORTHOLE_BADGES (scarlet.png and so on) to
// PORTHOLE_BADGE_SHEET. Skipped otherwise.
func TestBadgeSheet(t *testing.T) {
	from, out := os.Getenv("PORTHOLE_BADGES"), os.Getenv("PORTHOLE_BADGE_SHEET")
	if from == "" || out == "" {
		t.Skip("no folder named")
	}
	badges = OpenBadges("")
	defer func() { badges = nil }()
	now := time.Date(2026, 12, 16, 20, 47, 38, 0, time.UTC)
	names := []string{"scarlet", "emerald", "sapphire", "amber"}
	const cell = 250
	sheet := image.NewRGBA(image.Rect(0, 0, len(names)*cell+5, cell+5))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x44, 0x44, 0x44, 255}), image.Point{}, draw.Src)
	for i, name := range names {
		data, err := os.ReadFile(from + "/" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err := badges.Set(name, data); err != nil {
			t.Fatal(err)
		}
		picture, err := RenderSVG(faces[name](now, 38, "de", "", ""))
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < Side; y++ {
			for x := 0; x < Side; x++ {
				if inside[y*Side+x] {
					sheet.Set(i*cell+5+x, 5+y, picture.At(x, y))
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, sheet); err != nil {
		t.Fatal(err)
	}
}

// Writes the newspaper face with a few real-looking headlines to
// PORTHOLE_PAPER_SHEET. Skipped otherwise.
func TestPaperSheet(t *testing.T) {
	out := os.Getenv("PORTHOLE_PAPER_SHEET")
	if out == "" {
		t.Skip("no file named")
	}
	old := paperName
	paperName = "Der Tagesprophet"
	defer func() { paperName, news = old, nil }()
	headlines := []string{
		"Neue Euro-Scheine: Hast du mal nen Mauerläufer?",
		"Lawinenrettung: So rettete Kira einem Snowboarder das Leben",
		"Städtische Finanzen: „Die finanzielle Lage Münchens war noch nie so ernst wie heute“",
		"Volkswagen-Aufsichtsrat genehmigt US-Werk für Audi",
	}
	const cell = 250
	sheet := image.NewRGBA(image.Rect(0, 0, len(headlines)*cell+5, cell+5))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x44, 0x44, 0x44, 255}), image.Point{}, draw.Src)
	now := time.Date(2026, 12, 16, 20, 47, 38, 0, time.UTC)
	for i, headline := range headlines {
		news = &News{headlines: []string{headline}}
		picture, err := RenderSVG(paperFace(now, 38, "de", "", ""))
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < Side; y++ {
			for x := 0; x < Side; x++ {
				if inside[y*Side+x] {
					sheet.Set(i*cell+5+x, 5+y, picture.At(x, y))
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, sheet); err != nil {
		t.Fatal(err)
	}
}
