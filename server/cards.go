package main

// Cards: the ready-made things the display can show. Each becomes an SVG
// picture of 240 x 240, of which the display shows the inscribed circle.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Card is what callers hand in: the tools' arguments and the API's body.
type Card struct {
	Kind string `json:"kind"`
	// status
	State  string `json:"state,omitempty"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
	// value: a number or a short text
	Value any    `json:"value,omitempty"`
	Label string `json:"label,omitempty"`
	Unit  string `json:"unit,omitempty"`
	Color string `json:"color,omitempty"`
	// progress
	Percent float64 `json:"percent,omitempty"`
	// text
	Text string `json:"text,omitempty"`
	// svg
	SVG string `json:"svg,omitempty"`
	// timer
	Seconds float64 `json:"seconds,omitempty"`
	// letter: a message from someone, and how many more are waiting
	From string `json:"from,omitempty"`
	More int    `json:"more,omitempty"`
	Lang string `json:"lang,omitempty"`
	// animation
	Frames []string `json:"frames,omitempty"`
	FPS    float64  `json:"fps,omitempty"`
	Loop   *bool    `json:"loop,omitempty"`
	// After this many seconds the clock comes back.
	TTL float64 `json:"ttl_seconds,omitempty"`

	// For the cards the server draws by itself.
	step int
	left float64
}

const (
	background = "#0b0f14"
	textColour = "#f1f5f9"
	dimColour  = "#94a3b8"
)

type look struct{ colour, icon string }

var states = map[string]look{
	"working": {"#3b82f6", "dots"},
	"waiting": {"#f59e0b", "question"},
	"done":    {"#22c55e", "tick"},
	"error":   {"#ef4444", "cross"},
	"idle":    {"#64748b", "dash"},
}

var stateNames = []string{"working", "waiting", "done", "error", "idle"}

var colours = map[string]string{
	"blue": "#3b82f6", "amber": "#f59e0b", "green": "#22c55e", "red": "#ef4444",
	"grey": "#64748b", "purple": "#a855f7", "cyan": "#06b6d4", "white": "#f1f5f9",
}

var colourNames = []string{"blue", "amber", "green", "red", "grey", "purple", "cyan", "white"}

var kinds = []string{"status", "value", "progress", "text", "letter", "news", "qr", "svg", "timer", "animation"}

var xmlEscaper = strings.NewReplacer("<", "&lt;", ">", "&gt;", "&", "&amp;", `"`, "&quot;", "'", "&#39;")

func escapeXML(text string) string { return xmlEscaper.Replace(text) }

// colourOf gives a named colour or "#rrggbb"; anything else the fallback.
func colourOf(input, fallback string) string {
	if c, ok := colours[input]; ok {
		return c
	}
	if len(input) == 7 && input[0] == '#' {
		if _, err := strconv.ParseUint(input[1:], 16, 32); err == nil {
			return input
		}
	}
	return fallback
}

// wrap breaks text into lines no wider than `width` pixels at a font size,
// at most maxLines of them; what does not fit ends in an ellipsis.
func wrap(text string, width, size float64, bold bool, maxLines int) []string {
	fits := func(line string) bool { return TextWidth(line, size, bold) <= width }
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		// A word wider than a line is cut.
		for !fits(word) {
			cut := len([]rune(word)) - 1
			for cut > 1 && !fits(string([]rune(word)[:cut])) {
				cut--
			}
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			lines = append(lines, string([]rune(word)[:cut]))
			word = string([]rune(word)[cut:])
		}
		switch {
		case line == "":
			line = word
		case fits(line + " " + word):
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		for len(last) > 1 && !fits(string(last)+"…") {
			last = last[:len(last)-1]
		}
		lines[maxLines-1] = strings.TrimRight(string(last), " ") + "…"
	}
	return lines
}

func page(inner string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240" viewBox="0 0 240 240"><rect width="240" height="240" fill="%s"/>%s</svg>`, background, inner)
}

func textLines(texts []string, y, size float64, fill string, bold bool, gap float64) string {
	weight := 400
	if bold {
		weight = 700
	}
	var b strings.Builder
	for i, text := range texts {
		fmt.Fprintf(&b, `<text x="120" y="%.1f" text-anchor="middle" font-size="%g" font-weight="%d" fill="%s">%s</text>`,
			y+float64(i)*size*gap, size, weight, fill, escapeXML(text))
	}
	return b.String()
}

func ring(colour string, width, opacity float64) string {
	return fmt.Sprintf(`<circle cx="120" cy="120" r="%g" fill="none" stroke="%s" stroke-width="%g" opacity="%g"/>`, 120-width/2, colour, width, opacity)
}

// arc is part of a ring, clockwise from the top, for a share of 0..1.
func arc(share float64, colour string) string {
	const width = 14.0
	r := 120 - width/2 - 2
	if share >= 0.999 {
		return fmt.Sprintf(`<circle cx="120" cy="120" r="%g" fill="none" stroke="%s" stroke-width="%g"/>`, r, colour, width)
	}
	if share <= 0 {
		return ""
	}
	angle := share * 2 * math.Pi
	large := 0
	if share > 0.5 {
		large = 1
	}
	return fmt.Sprintf(`<path d="M120 %g A%g %g 0 %d 1 %.2f %.2f" fill="none" stroke="%s" stroke-width="%g" stroke-linecap="round"/>`,
		120-r, r, r, large, 120+r*math.Sin(angle), 120-r*math.Cos(angle), colour, width)
}

func icon(name, colour string, step int) string {
	stroke := fmt.Sprintf(`fill="none" stroke="%s" stroke-width="9" stroke-linecap="round" stroke-linejoin="round"`, colour)
	switch name {
	case "tick":
		return fmt.Sprintf(`<path d="M96 62 L113 79 L146 44" %s/>`, stroke)
	case "cross":
		return fmt.Sprintf(`<path d="M100 42 L140 82 M140 42 L100 82" %s/>`, stroke)
	case "question":
		return fmt.Sprintf(`<text x="120" y="84" text-anchor="middle" font-size="64" font-weight="700" fill="%s">?</text>`, colour)
	case "dash":
		return fmt.Sprintf(`<path d="M98 62 L142 62" %s/>`, stroke)
	}
	// Dots; with a step, one of them is lit in turn.
	var b strings.Builder
	for i, x := range []int{96, 120, 144} {
		radius, opacity := 8, 1.0
		if step >= 0 && i != step%3 {
			radius, opacity = 6, 0.35
		}
		fmt.Fprintf(&b, `<circle cx="%d" cy="62" r="%d" fill="%s" opacity="%g"/>`, x, radius, colour, opacity)
	}
	return b.String()
}

func statusCard(c Card) string {
	how, ok := states[c.State]
	if !ok {
		how = states["working"]
	}
	titleSize := 28.0
	if TextWidth(c.Title, titleSize, true) > 180 {
		titleSize = 22
	}
	titleLines := wrap(c.Title, 186, titleSize, true, 2)
	detailY := 128 + float64(len(titleLines))*titleSize*1.2
	detailLines := wrap(c.Detail, 168-float64(len(titleLines)-1)*24, 16, false, 4-len(titleLines))
	return page(ring(how.colour, 10, 1) + icon(how.icon, how.colour, c.step) +
		textLines(titleLines, 124, titleSize, textColour, true, 1.2) +
		textLines(detailLines, detailY, 16, dimColour, false, 1.25))
}

func valueText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return fmt.Sprint(value)
}

func valueCard(c Card) string {
	text := valueText(c.Value)
	size := 96.0
	for size > 26 && TextWidth(text, size, true) > 190 {
		size -= 4
	}
	return page(textLines(wrap(c.Label, 150, 18, false, 2), 58, 18, dimColour, false, 1.25) +
		fmt.Sprintf(`<text x="120" y="%.1f" text-anchor="middle" font-size="%g" font-weight="700" fill="%s">%s</text>`,
			128+size*0.3, size, colourOf(c.Color, textColour), escapeXML(text)) +
		textLines(wrap(c.Unit, 140, 18, false, 1), 196, 18, dimColour, false, 1.25))
}

func progressCard(c Card) string {
	share := math.Min(100, math.Max(0, c.Percent)) / 100
	return page(`<circle cx="120" cy="120" r="111" fill="none" stroke="#1e293b" stroke-width="14"/>` +
		arc(share, colourOf(c.Color, colours["blue"])) +
		fmt.Sprintf(`<text x="120" y="134" text-anchor="middle" font-size="62" font-weight="700" fill="%s">%d<tspan font-size="28" fill="%s">%%</tspan></text>`,
			textColour, int(math.Round(share*100)), dimColour) +
		textLines(wrap(c.Label, 150, 16, false, 2), 164, 16, dimColour, false, 1.25))
}

func textCard(c Card) string {
	colour := colourOf(c.Color, textColour)
	// The largest size at which the text fits in the round window.
	sizes := []float64{44, 36, 30, 26, 22, 18, 15}
	for i, size := range sizes {
		maxLines := int(156 / (size * 1.25))
		lines := wrap(c.Text, 184, size, true, maxLines+1)
		if len(lines) <= maxLines || i == len(sizes)-1 {
			if len(lines) > maxLines {
				lines = wrap(c.Text, 184, size, true, maxLines)
			}
			top := 120 - float64(len(lines)-1)*size*1.25/2 + size*0.35
			return page(textLines(lines, top, size, colour, true, 1.25))
		}
	}
	return page("")
}

// helmWheel draws a small ship's wheel of seven spokes, turned by an angle.
func helmWheel(cx, cy, r, turn float64, colour string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%.1f" fill="none" stroke="%s" stroke-width="2.5"/>`, cx, cy, r*0.62, colour)
	for i := 0; i < 7; i++ {
		sin, cos := math.Sincos(float64(i)*2*math.Pi/7 + turn)
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="2.5" stroke-linecap="round"/>`,
			cx+r*0.2*sin, cy-r*0.2*cos, cx+r*sin, cy-r*cos, colour)
	}
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%.1f" fill="%s"/>`, cx, cy, r*0.2, colour)
	return b.String()
}

// Where the clock's dot for a second sits.
func podAt(second int) (x, y float64) {
	sin, cos := math.Sincos(float64(second) * math.Pi / 30)
	return 120 + 113*sin, 120 - 113*cos
}

// timerCard is a countdown: a ring that runs down and the time left.
func timerCard(c Card) string {
	seconds := int(math.Max(0, math.Ceil(c.left)))
	share := math.Min(1, math.Max(0, c.left/c.Seconds))
	colour := colourOf(c.Color, colours["blue"])
	if seconds <= 10 {
		colour = colours["amber"]
	}
	text := fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	size := 62.0
	if seconds >= 3600 {
		text = fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
		size = 44
	}
	return page(`<circle cx="120" cy="120" r="111" fill="none" stroke="#1e293b" stroke-width="14"/>` + arc(share, colour) +
		fmt.Sprintf(`<text x="120" y="%.1f" text-anchor="middle" font-size="%g" font-weight="700" fill="%s">%s</text>`, 120+size*0.36, size, textColour, text) +
		textLines(wrap(c.Label, 150, 16, false, 2), 170, 16, dimColour, false, 1.25))
}

// timeupCard is the end of a countdown; the step makes it blink.
func timeupCard(c Card) string {
	opacity, fill := 1.0, textColour
	if c.step%2 == 1 {
		opacity, fill = 0.25, dimColour
	}
	return page(ring(colours["amber"], 14, opacity) +
		textLines([]string{"Time's up"}, 124, 32, fill, true, 1) +
		textLines(wrap(c.Label, 160, 16, false, 2), 156, 16, dimColour, false, 1.25))
}

// letterCard is a message from someone: ink on paper under a wax seal.
func letterCard(c Card) string {
	const paper, ink, faint = "#ead9b0", "#3d2712", "#7b5a34"
	inner := `<circle cx="120" cy="120" r="108" fill="none" stroke="#b79d68" stroke-width="1.5"/>`
	top := 62.0 // where the words may begin
	if seal := badges.For("seal"); seal != "" {
		// A seal of one's own (see badges.go), larger than the drawn one.
		inner += fmt.Sprintf(`<image x="91" y="12" width="58" height="58" href="%s"/>`, seal)
		top = 74
	} else {
		inner += `<circle cx="120" cy="40" r="15" fill="#8f1d1d"/><circle cx="120" cy="40" r="10.5" fill="none" stroke="#c75252" stroke-width="1.5"/>` +
			`<path d="M113 40 l5 5 l9 -10" fill="none" stroke="#f1d9d9" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>`
	}
	from := strings.TrimSpace(c.From)
	low := 196.0 // where they must end
	if from != "" {
		low = 180
	}
	if c.More > 0 {
		low -= 4
	}
	room := low - top
	// The largest size at which the words fit.
	sizes := []float64{32, 28, 25, 22, 19, 17, 15}
	for i, size := range sizes {
		maxLines := int(room / (size * 1.2))
		lines := wrap(c.Text, 178, size, true, maxLines+1)
		if (len(lines) <= maxLines && maxLines > 0) || i == len(sizes)-1 {
			if len(lines) > maxLines {
				lines = wrap(c.Text, 178, size, true, max(maxLines, 1))
			}
			first := top + (room-float64(len(lines))*size*1.2)/2 + size*0.9
			for j, text := range lines {
				inner += fmt.Sprintf(`<text x="120" y="%.1f" text-anchor="middle" font-size="%g" font-weight="700" font-style="italic" fill="%s">%s</text>`,
					first+float64(j)*size*1.2, size, ink, escapeXML(text))
			}
			break
		}
	}
	under := 202.0
	if c.More > 0 {
		// More letters are waiting: say so, at the very bottom.
		waiting := fmt.Sprintf("+ %d more", c.More)
		if c.Lang == "de" {
			waiting = fmt.Sprintf("+ %d weitere", c.More)
			if c.More == 1 {
				waiting = "+ 1 weiterer"
			}
		}
		inner += fmt.Sprintf(`<text x="120" y="216" text-anchor="middle" font-size="12" font-weight="700" fill="#8f1d1d">%s</text>`, waiting)
		under = 198
	}
	if from != "" {
		name := wrap(from, 130, 15, false, 1)
		inner += fmt.Sprintf(`<text x="120" y="%g" text-anchor="middle" font-size="15" font-style="italic" fill="%s">— %s</text>`, under, faint, escapeXML(strings.Join(name, "")))
	}
	return faceOn(paper, inner)
}

// qrCard is a QR code for an address, in deep scarlet on gold, with a line
// above it and one below.
func qrCard(c Card) (string, error) {
	code, err := QRCode(c.Text)
	if err != nil {
		return "", err
	}
	const paper, ink, faint = "#e9c56a", "#5c0a12", "#5c0a12" // deep scarlet on gold
	module := 150 / len(code)                                 // whole pixels, so that the edges are sharp
	side := module * len(code)
	left, top := (Side-side)/2, (Side-side)/2+2
	var b strings.Builder
	fmt.Fprintf(&b, `<circle cx="120" cy="120" r="115" fill="none" stroke="%s" stroke-width="5"/>`, ink)
	for y, row := range code {
		// each run of dark modules in a row is one rectangle
		for x := 0; x < len(row); x++ {
			if !row[x] {
				continue
			}
			start := x
			for x+1 < len(row) && row[x+1] {
				x++
			}
			fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s"/>`, left+start*module, top+y*module, (x-start+1)*module, module, ink)
		}
	}
	above, below := wrap(c.Title, 150, 13, true, 1), wrap(c.Detail, 150, 13, false, 1)
	if len(above) > 0 {
		fmt.Fprintf(&b, `<text x="120" y="%d" text-anchor="middle" font-size="13" font-weight="700" fill="%s">%s</text>`, top-9, ink, escapeXML(above[0]))
	}
	if len(below) > 0 {
		fmt.Fprintf(&b, `<text x="120" y="%d" text-anchor="middle" font-size="13" fill="%s">%s</text>`, top+side+18, faint, escapeXML(below[0]))
	}
	return faceOn(paper, b.String()), nil
}

// svgFor gives the SVG for a card that stands still. The error is fit to be
// shown to whoever sent the card.
func svgFor(c Card) (string, error) {
	switch c.Kind {
	case "status":
		if c.State == "" {
			c.State = "working"
		}
		if _, ok := states[c.State]; !ok {
			return "", fmt.Errorf("unknown state %q; use one of %s", c.State, strings.Join(stateNames, ", "))
		}
		if c.step == 0 && c.State == "working" {
			c.step = -1 // all dots lit, unless told which
		}
		return statusCard(c), nil
	case "value":
		return valueCard(c), nil
	case "progress":
		return progressCard(c), nil
	case "text":
		if strings.TrimSpace(c.Text) == "" {
			return "", errors.New("text is empty")
		}
		return textCard(c), nil
	case "letter":
		if strings.TrimSpace(c.Text) == "" {
			return "", errors.New("text is empty")
		}
		return letterCard(c), nil
	case "qr":
		if strings.TrimSpace(c.Text) == "" {
			return "", errors.New("text is empty")
		}
		return qrCard(c)
	case "news":
		// A headline just in, on the paper's front page.
		if strings.TrimSpace(c.Text) == "" {
			return "", errors.New("text is empty")
		}
		foot := "· just in ·"
		if c.Lang == "de" {
			foot = "· soeben ·"
		}
		return paperPage(time.Now(), c.Text, foot, -1, c.Lang, ""), nil
	case "svg":
		if !strings.Contains(c.SVG, "<svg") {
			return "", errors.New("svg must be an SVG document")
		}
		if len(c.SVG) > 400_000 {
			return "", errors.New("svg is too large (400 kB at most)")
		}
		return c.SVG, nil
	}
	return "", fmt.Errorf("unknown kind %q; use one of %s", c.Kind, strings.Join(kinds, ", "))
}
