package main

// Clock faces: what the display shows when nobody has anything to say. All
// of them count the seconds with sixty marks round the rim, which light up
// one by one; that is what lets a display play a minute by itself (see
// Screen.clock).

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// A Face draws the clock: the time, the marks up to `lit` lit, and
// optionally a short note under the date (a countdown, say). `marks` is a
// colour for the marks that count the seconds, or "" for the face's own.
type Face func(now time.Time, lit int, lang, note, marks string) string

var faces = map[string]Face{
	"helm":      helmFace,
	"snitch":    snitchFace,
	"gold":      goldFace,
	"parchment": parchmentFace,
	"paper":     paperFace,
	"scarlet":   colourFace("scarlet", "#6d0f14", "#e3b23c", "#f6e7c1"),
	"emerald":   colourFace("emerald", "#103d26", "#c9d1d3", "#eef3f0"),
	"sapphire":  colourFace("sapphire", "#0d1b45", "#c08a4a", "#e9eefb"),
	"amber":     colourFace("amber", "#e9b52c", "#1c1a17", "#1c1a17"),
}

// The faces in the order they are offered. "sky", the enchanted ceiling, is
// one too, but drawn differently: see sky.go.
var faceNames = []string{"snitch", "sky", "gold", "parchment", "paper", "scarlet", "emerald", "sapphire", "amber", "helm"}

func validFace(name string) bool {
	_, ok := faces[name]
	return ok || name == "sky"
}

var (
	weekdaysDE = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	monthsDE   = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
)

// weekday and date as they are written in a language ("de", or English).
func weekday(now time.Time, lang string) string {
	if lang == "de" {
		return weekdaysDE[now.Weekday()]
	}
	return now.Format("Monday")
}

func dayAndMonth(now time.Time, lang string) string {
	if lang == "de" {
		return fmt.Sprintf("%d. %s", now.Day(), monthsDE[now.Month()-1])
	}
	return now.Format("2 January")
}

// dots draws the sixty marks as dots.
func dots(lit int, on, off string) string {
	var b strings.Builder
	for i := 0; i < 60; i++ {
		x, y := podAt(i)
		radius, colour := 2.0, off
		if i <= lit {
			radius, colour = 3.2, on
		}
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%g" fill="%s"/>`, x, y, radius, colour)
	}
	return b.String()
}

func line(y, size float64, fill, text string, bold, italic bool) string {
	if text == "" {
		return ""
	}
	weight, style := 400, "normal"
	if bold {
		weight = 700
	}
	if italic {
		style = "italic"
	}
	return fmt.Sprintf(`<text x="120" y="%g" text-anchor="middle" font-size="%g" font-weight="%d" font-style="%s" fill="%s">%s</text>`,
		y, size, weight, style, fill, escapeXML(text))
}

// noteLine is the note under the date, as large as fits its width.
func noteLine(y float64, fill, text string) string {
	size := 14.0
	for size > 9 && TextWidth(text, size, false) > 150 {
		size -= 0.5
	}
	return line(y, size, fill, text, false, true)
}

// or gives a colour of one's own choosing, or else the face's.
func or(chosen, own string) string {
	if chosen != "" {
		return chosen
	}
	return own
}

func faceOn(colour, inner string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240" viewBox="0 0 240 240"><rect width="240" height="240" fill="%s"/>%s</svg>`, colour, inner)
}

// helmFace is the original: hours over minutes, a small helm at the side.
func helmFace(now time.Time, lit int, lang, note, marks string) string {
	const blue = "#326ce5"
	date := strings.ToLower(now.Format("Mon 2"))
	if lang == "de" {
		date = strings.ToLower(weekdaysDE[now.Weekday()][:2]) + fmt.Sprintf(" %d", now.Day())
	}
	return page(dots(lit, or(marks, blue), "#1e293b") +
		helmWheel(196, 118, 17, float64(now.Minute())*math.Pi/30, blue) +
		fmt.Sprintf(`<text x="104" y="112" text-anchor="middle" font-size="88" font-weight="700" fill="%s">%s</text>`, textColour, now.Format("15")) +
		fmt.Sprintf(`<text x="104" y="188" text-anchor="middle" font-size="88" font-weight="700" fill="%s">%s</text>`, blue, now.Format("04")) +
		fmt.Sprintf(`<text x="196" y="158" text-anchor="middle" font-size="13" font-family="monospace" fill="#64748b">%s</text>`, date))
}

// wingedBall is a small golden ball with a wing on either side.
func wingedBall(cx, cy, r float64, gold, pale string) string {
	var b strings.Builder
	for _, side := range []float64{1, -1} {
		// three feathers each, the longest on top
		for i, f := range []struct{ length, drop, width float64 }{{4.2, -0.9, 0.9}, {3.4, 0.1, 0.8}, {2.4, 0.9, 0.7}} {
			x0, y0 := cx+side*r*0.8, cy-r*0.15+float64(i)*r*0.2
			x1, y1 := cx+side*r*(0.8+f.length), cy+r*f.drop
			fmt.Fprintf(&b, `<path d="M%.1f %.1f Q%.1f %.1f %.1f %.1f Q%.1f %.1f %.1f %.1f Z" fill="%s"/>`,
				x0, y0, (x0+x1)/2, y0-r*(1.5-0.4*float64(i)), x1, y1, (x0+x1)/2, y0+r*f.width*0.4, x0, y0+r*0.35, pale)
		}
	}
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="%s"/>`, cx, cy, r, gold)
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="none" stroke="#7a5a12" stroke-width="1" opacity="0.6"/>`, cx, cy, r*0.6)
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="#fff6d0" opacity="0.7"/>`, cx-r*0.35, cy-r*0.35, r*0.22)
	return b.String()
}

// snitchFace makes the display part of the golden ball it sits in: polished
// gold, engraved with rings and curls like the ball itself, the time cut
// into it. The seconds are sixty small studs round the rim that catch the
// light one by one.
func snitchFace(now time.Time, lit int, lang, note, marks string) string {
	const deep, shine = "#5a3d08", "#fff3c0"
	// Cut into the metal: a dark line with a bright edge below it.
	engraved := func(shape string, width float64) string {
		return fmt.Sprintf(`<g fill="none" stroke-linecap="round"><g transform="translate(0.9 1.1)" stroke="%s" stroke-width="%g" opacity="0.55">%s</g><g stroke="%s" stroke-width="%g" opacity="0.8">%s</g></g>`,
			shine, width, shape, deep, width, shape)
	}
	var curls strings.Builder
	for _, side := range []float64{1, -1} {
		// above the time, a pair of curls that spread like wings; below
		// it, a smaller pair
		x := func(d float64) float64 { return 120 + side*d }
		fmt.Fprintf(&curls, `<path d="M%.1f 84 C%.1f 60 %.1f 46 %.1f 56 C%.1f 64 %.1f 76 %.1f 72 C%.1f 69 %.1f 62 %.1f 63"/>`,
			x(4), x(22), x(62), x(78), x(88), x(78), x(66), x(58), x(60), x(66))
		fmt.Fprintf(&curls, `<path d="M%.1f 84 C%.1f 72 %.1f 66 %.1f 70"/>`, x(4), x(14), x(30), x(40))
		fmt.Fprintf(&curls, `<path d="M%.1f 196 C%.1f 208 %.1f 212 %.1f 204 C%.1f 198 %.1f 196 %.1f 200"/>`,
			x(4), x(16), x(40), x(46), x(50), x(42), x(38))
	}
	var studs strings.Builder
	for i := 0; i < 60; i++ {
		x, y := podAt(i)
		if i <= lit {
			fmt.Fprintf(&studs, `<circle cx="%.1f" cy="%.1f" r="3.2" fill="%s"/>`, x, y, or(marks, shine))
		} else {
			fmt.Fprintf(&studs, `<circle cx="%.1f" cy="%.1f" r="2.1" fill="%s" opacity="0.75"/>`, x, y, deep)
		}
	}
	text := func(y, size float64, words string, bold bool) string {
		weight := 400
		if bold {
			weight = 700
		}
		return fmt.Sprintf(`<text x="121" y="%g" text-anchor="middle" font-size="%g" font-weight="%d" fill="%s" opacity="0.6">%s</text><text x="120" y="%g" text-anchor="middle" font-size="%g" font-weight="%d" fill="#3a2604">%s</text>`,
			y+1.3, size, weight, shine, escapeXML(words), y, size, weight, escapeXML(words))
	}
	noteSize := 13.0
	for noteSize > 9 && TextWidth(note, noteSize, false) > 120 {
		noteSize -= 0.5
	}
	inner := `<defs><radialGradient id="ball" cx="0.38" cy="0.3" r="0.85"><stop offset="0" stop-color="#fbe9a6"/><stop offset="0.35" stop-color="#e6bb47"/><stop offset="0.75" stop-color="#c2912a"/><stop offset="1" stop-color="#8c6715"/></radialGradient></defs>` +
		`<rect width="240" height="240" fill="url(#ball)"/>` +
		engraved(`<circle cx="120" cy="120" r="103"/>`, 1.6) +
		engraved(curls.String(), 2.2) +
		studs.String() +
		text(144, 60, now.Format("15:04"), true) +
		text(168, 15, weekday(now, lang)+", "+dayAndMonth(now, lang), false)
	if note != "" {
		inner += text(186, noteSize, note, false)
	}
	return `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240" viewBox="0 0 240 240">` + inner + `</svg>`
}

// goldFace: gold on black, a winged ball above the time.
func goldFace(now time.Time, lit int, lang, note, marks string) string {
	const gold, pale, dim = "#e2b33c", "#f3dc9a", "#8f7a45"
	inner := dots(lit, or(marks, gold), "#2a2415") +
		wingedBall(120, 52, 9, gold, pale) +
		line(134, 64, pale, now.Format("15:04"), true, false) +
		line(162, 16, dim, weekday(now, lang)+", "+dayAndMonth(now, lang), false, false) +
		noteLine(186, gold, note)
	return faceOn("#0c0a06", inner)
}

// parchmentFace: ink on old paper; the seconds are footprints walking round.
func parchmentFace(now time.Time, lit int, lang, note, marks string) string {
	const ink, faint = "#4a2f16", "#d2bd8f"
	var steps strings.Builder
	for i := 0; i < 60; i++ {
		x, y := podAt(i)
		colour := faint
		if i <= lit {
			colour = or(marks, ink)
		}
		// a footprint: sole and heel, pointing the way the walk goes, and
		// left and right foot in turn
		angle := float64(i)*6 + 90
		side := 1.4
		if i%2 == 1 {
			side = -1.4
		}
		fmt.Fprintf(&steps, `<g transform="translate(%.1f %.1f) rotate(%.0f) translate(0 %.1f)" fill="%s"><ellipse cx="1.2" cy="0" rx="2.4" ry="1.5"/><circle cx="-2.6" cy="0" r="1.1"/></g>`,
			x, y, angle, side, colour)
	}
	inner := `<circle cx="120" cy="120" r="101" fill="none" stroke="#b79d68" stroke-width="1.2"/>` +
		`<circle cx="120" cy="120" r="97" fill="none" stroke="#b79d68" stroke-width="0.6"/>` +
		steps.String() +
		line(92, 17, "#7b5a34", weekday(now, lang), false, true) +
		line(142, 62, ink, now.Format("15:04"), true, true) +
		line(168, 16, "#7b5a34", dayAndMonth(now, lang), false, true) +
		noteLine(190, ink, note)
	return faceOn("#ead9b0", inner)
}

// paperFace is the front page of a newspaper: its name, the day, and under
// them a headline from the news (see news.go), a new one every minute. The
// time is small, in the corner where a paper has its price.
func paperFace(now time.Time, lit int, lang, note, marks string) string {
	headline := news.Headline(now)
	if headline == "" {
		headline = "No news today."
		if lang == "de" {
			headline = "Heute keine Nachrichten."
		}
	}
	return paperPage(now, headline, now.Format("15:04"), lit, lang, marks)
}

// paperPage prints the paper's front page with a headline, and at its foot
// the time or whatever else is given.
func paperPage(now time.Time, headline, foot string, lit int, lang, marks string) string {
	const paper, ink, grey = "#e9e2cf", "#1d1a16", "#6b6558"
	var ticks strings.Builder
	for i := 0; i < 60; i++ {
		x, y := podAt(i)
		radius, colour := 1.6, "#c9c0a8"
		if i <= lit {
			radius, colour = 2.8, or(marks, ink)
		}
		fmt.Fprintf(&ticks, `<circle cx="%.1f" cy="%.1f" r="%g" fill="%s"/>`, x, y, radius, colour)
	}
	// the name, as wide as it may be
	nameSize := 22.0
	for nameSize > 12 && TextWidth(paperName, nameSize, true) > 150 {
		nameSize -= 0.5
	}
	// Many papers put a word or two before a colon ("Weather: ..."): that
	// goes above the headline, small, as papers print it.
	kicker := ""
	if before, after, found := strings.Cut(headline, ": "); found && len([]rune(before)) <= 28 && len([]rune(after)) >= 12 {
		kicker, headline = before, after
	}
	room, first := 88.0, 86.0
	var words strings.Builder
	if kicker != "" {
		kickerSize := 11.5
		for kickerSize > 8 && TextWidth(strings.ToUpper(kicker), kickerSize, true) > 150 {
			kickerSize -= 0.5
		}
		fmt.Fprintf(&words, `<text x="120" y="97" text-anchor="middle" font-size="%g" font-weight="700" fill="#8f1d1d">%s</text>`, kickerSize, escapeXML(strings.ToUpper(kicker)))
		room, first = 76, 100
	}
	// the headline, as large as fits
	var lines []string
	size := 21.0
	for ; size >= 12; size-- {
		width := 172 - (21-size)*1.5
		lines = wrap(headline, width, size, true, 6)
		// (a size at which a long word would have to be cut in two is
		// passed over while there are smaller ones)
		whole := true
		for _, word := range strings.Fields(headline) {
			whole = whole && TextWidth(word, size, true) <= width
		}
		if float64(len(lines))*size*1.16 <= room && (whole || size == 12) {
			break
		}
	}
	if size < 12 {
		size = 12
		lines = wrap(headline, 180, size, true, int(room/(12*1.16)))
	}
	top := first + (room-float64(len(lines))*size*1.16)/2 + size*0.85
	for i, text := range lines {
		fmt.Fprintf(&words, `<text x="120" y="%.1f" text-anchor="middle" font-size="%g" font-weight="700" fill="%s">%s</text>`, top+float64(i)*size*1.16, size, ink, escapeXML(text))
	}
	inner := ticks.String() +
		fmt.Sprintf(`<text x="120" y="52" text-anchor="middle" font-size="%g" font-weight="700" font-style="italic" fill="%s">%s</text>`, nameSize, ink, escapeXML(paperName)) +
		fmt.Sprintf(`<path d="M52 60 H188 M52 63.5 H188" stroke="%s" stroke-width="1.2"/><path d="M40 80 H200" stroke="%s" stroke-width="0.8"/>`, ink, ink) +
		fmt.Sprintf(`<text x="120" y="75" text-anchor="middle" font-size="10.5" fill="%s">%s</text>`, grey, escapeXML(strings.ToUpper(weekday(now, lang)+" · "+dayAndMonth(now, lang)))) +
		words.String() +
		fmt.Sprintf(`<path d="M56 184 H184" stroke="%s" stroke-width="0.8"/>`, ink) +
		line(206, 21, ink, foot, true, false)
	return faceOn(paper, inner)
}

// colourFace: one strong colour with a second for the marks and the stripes
// of a scarf; the time in a third.
//
// If the face has been given a badge (see badges.go), that takes the place
// of the scarf.
func colourFace(name, main, accent, text string) Face {
	return func(now time.Time, lit int, lang, note, marks string) string {
		// the scarf: a band of stripes across the top of the face
		var scarf strings.Builder
		if badge := badges.For(name); badge != "" {
			// With a badge the face steps back: dark, with only a breath
			// of its colour, so that the badge is what one sees.
			dark, _ := parseColor(main)
			deep := fmt.Sprintf("#%02x%02x%02x", 8+int(dark.R)/9, 8+int(dark.G)/9, 10+int(dark.B)/9)
			glow, time := accent, text
			if name == "amber" { // its own colours are dark on bright
				deep, glow, time = "#14110a", main, "#f6e7c1"
			}
			seconds := or(marks, glow)
			return faceOn(deep, `<g opacity="0.3">`+dots(-1, seconds, seconds)+`</g>`+litDots(lit, seconds)+
				fmt.Sprintf(`<image x="70" y="16" width="100" height="100" href="%s"/>`, badge)+
				line(165, 54, time, now.Format("15:04"), true, false)+
				line(187, 14, glow, weekday(now, lang)+", "+dayAndMonth(now, lang), false, false)+
				noteLine(204, time, note))
		} else {
			for i := 0; i < 5; i++ {
				if i%2 == 0 {
					fmt.Fprintf(&scarf, `<rect x="0" y="%d" width="240" height="9" fill="%s" opacity="0.9"/>`, 42+i*9, accent)
				}
			}
		}
		// the unlit marks: the accent, mostly faded into the main colour
		seconds := or(marks, accent)
		inner := `<g opacity="0.28">` + dots(-1, seconds, seconds) + `</g>` + litDots(lit, seconds) +
			scarf.String() +
			line(158, 62, text, now.Format("15:04"), true, false) +
			line(182, 15, accent, weekday(now, lang)+", "+dayAndMonth(now, lang), false, false) +
			noteLine(201, text, note)
		return faceOn(main, inner)
	}
}

// litDots draws only the marks that are lit.
func litDots(lit int, colour string) string {
	var b strings.Builder
	for i := 0; i <= lit && i < 60; i++ {
		x, y := podAt(i)
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="3.2" fill="%s"/>`, x, y, colour)
	}
	return b.String()
}
