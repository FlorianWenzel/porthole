package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func render(t *testing.T, svg string) *image.RGBA {
	t.Helper()
	picture, err := RenderSVG(svg)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return picture
}

func near(c color.RGBA, r, g, b uint8) bool {
	d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
	return d(c.R, r) <= 6 && d(c.G, g) <= 6 && d(c.B, b) <= 6
}

func wrapSVG(inner string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240">` + inner + `</svg>`
}

func TestShapesAreFilledAndStroked(t *testing.T) {
	p := render(t, wrapSVG(`<rect width="100%" height="100%" fill="#102030"/>
		<rect x="20" y="20" width="60" height="40" fill="red" stroke="#00ff00" stroke-width="6"/>
		<circle cx="180" cy="60" r="30" fill="rgb(0, 0, 255)"/>
		<line x1="20" y1="200" x2="220" y2="200" stroke="white" stroke-width="10" stroke-linecap="round"/>
		<path d="M120 100 l40 60 h-80 z" style="fill: yellow; stroke: none"/>
		<g transform="translate(40 120)" opacity="0.5"><rect width="20" height="20" fill="white"/></g>`))
	checks := []struct {
		x, y    int
		r, g, b uint8
		what    string
	}{
		{5, 5, 0x10, 0x20, 0x30, "background"},
		{50, 40, 255, 0, 0, "inside the rectangle"},
		{20, 40, 0, 255, 0, "on the rectangle's border"},
		{180, 60, 0, 0, 255, "inside the circle"},
		{120, 200, 255, 255, 255, "on the line"},
		{17, 200, 255, 255, 255, "in the line's round end"},
		{120, 140, 255, 255, 0, "inside the triangle"},
		{50, 130, 0x88, 0x90, 0x98, "half-transparent white over the background"},
	}
	for _, c := range checks {
		if got := p.RGBAAt(c.x, c.y); !near(got, c.r, c.g, c.b) {
			t.Errorf("%s (%d, %d): got %v", c.what, c.x, c.y, got)
		}
	}
}

func TestPathsCurvesAndArcs(t *testing.T) {
	// A circle drawn as two arcs, a heart of curves, shorthand curves.
	p := render(t, wrapSVG(`<path d="M60 120a40 40 0 1 0 80 0a40 40 0 1 0-80 0z" fill="#f00"/>
		<path d="M170 60 C 150 40, 130 70, 170 100 S 190 40, 170 60 Z" fill="#0f0"/>
		<path d="M20 30 q 20 -20 40 0 t 40 0" fill="none" stroke="#00f" stroke-width="4"/>`))
	if !near(p.RGBAAt(100, 120), 255, 0, 0) || !near(p.RGBAAt(100, 85), 255, 0, 0) {
		t.Error("the circle of arcs is not filled")
	}
	if !near(p.RGBAAt(30, 120), 0, 0, 0) {
		t.Error("the circle of arcs spills")
	}
	if !near(p.RGBAAt(170, 80), 0, 255, 0) {
		t.Error("the curved shape is not filled")
	}
	if !near(p.RGBAAt(40, 20), 0, 0, 255) {
		t.Error("the curve is not stroked where it should run")
	}
}

func TestGradientsTextAndPictures(t *testing.T) {
	// A small picture to embed: two pixels wide, red and blue.
	tiny := image.NewRGBA(image.Rect(0, 0, 2, 1))
	tiny.Set(0, 0, color.RGBA{255, 0, 0, 255})
	tiny.Set(1, 0, color.RGBA{0, 0, 255, 255})
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, tiny)
	p := render(t, wrapSVG(`<defs><linearGradient id="g"><stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#fff"/></linearGradient></defs>
		<rect x="20" y="20" width="200" height="40" fill="url(#g)"/>
		<text x="120" y="130" text-anchor="middle" font-size="40" font-weight="bold" fill="white">Ahoy</text>
		<image x="100" y="180" width="40" height="20" preserveAspectRatio="none" href="data:image/png;base64,`+base64.StdEncoding.EncodeToString(encoded.Bytes())+`"/>`))
	left, right := p.RGBAAt(30, 40), p.RGBAAt(210, 40)
	if left.R > 40 || right.R < 215 {
		t.Errorf("the gradient runs from %v to %v", left, right)
	}
	lit := 0
	for y := 95; y < 140; y++ {
		for x := 60; x < 180; x++ {
			if p.RGBAAt(x, y).R > 200 {
				lit++
			}
		}
	}
	if lit < 500 {
		t.Errorf("text drew only %d bright pixels", lit)
	}
	if !near(p.RGBAAt(105, 190), 255, 0, 0) || !near(p.RGBAAt(135, 190), 0, 0, 255) {
		t.Error("the embedded picture is not where it belongs")
	}
	if w := TextWidth("Ahoy", 40, true); w < 60 || w > 120 {
		t.Errorf("text width %v is implausible", w)
	}
}

func TestOddInputDoesNoHarm(t *testing.T) {
	if _, err := RenderSVG("hello"); err == nil {
		t.Error("plain text passed for SVG")
	}
	if _, err := RenderSVG("<html><body/></html>"); err == nil {
		t.Error("HTML passed for SVG")
	}
	// None of these may panic or take long; what they draw does not matter.
	odd := []string{
		`<svg`, `<svg viewBox="0 0 0 0"><rect width="10" height="10"/></svg>`,
		wrapSVG(`<path d="M 10 10 L"/><path d="Z Z Z"/><path d="M1e400 5 A 0 0 0 1 1 5 5"/><path d="a1 1 0 2 2 3 3"/>`),
		wrapSVG(`<circle r="-5"/><rect width="-1" height="1e308" rx="1e308"/><polygon points="1"/>`),
		wrapSVG(`<g transform="scale(0) rotate(nan) matrix(1 2) bogus(3)"><rect width="9" height="9" stroke="red" stroke-width="1e9"/></g>`),
		wrapSVG(`<rect width="50" height="50" fill="url(#nope)" stroke="url(#self)"/><linearGradient id="self" href="#self"/>`),
		wrapSVG(`<text font-size="-3">x</text><text font-size="1e9">y</text><text><tspan dy="2em">` + strings.Repeat("z", 5000) + `</tspan></text>`),
		wrapSVG(`<image href="data:image/png;base64,AAAA"/><image href="http://example.com/a.png"/><image href="file:///etc/passwd"/>`),
		wrapSVG(`<line x1="0" y1="0" x2="240" y2="240" stroke="red" stroke-dasharray="0 0"/><line x2="9" stroke="red" stroke-dasharray="1e-9"/>`),
		wrapSVG(strings.Repeat("<g>", 200) + strings.Repeat("</g>", 200)),
	}
	for _, source := range odd {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = RenderSVG(source)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("took too long: %.60s", source)
		}
	}
	noise := make([]byte, 4000)
	for i := 0; i < 200; i++ {
		_, _ = rand.Read(noise)
		_, _ = RenderSVG(wrapSVG(`<path d="` + base64.StdEncoding.EncodeToString(noise) + `" stroke="red"/>`))
		_, _ = RenderSVG(wrapSVG(string(noise)))
	}
}

func TestTextIsBrokenIntoLinesThatFit(t *testing.T) {
	lines := wrap("Permission needed to push to the main branch", 160, 16, false, 2)
	if len(lines) != 2 || !strings.HasSuffix(lines[1], "…") {
		t.Errorf("got %q", lines)
	}
	for _, line := range wrap("Pneumonoultramicroscopicsilicovolcanoconiosis is long", 120, 20, true, 9) {
		if TextWidth(line, 20, true) > 121 {
			t.Errorf("line %q is too wide", line)
		}
	}
	if len(wrap("", 100, 16, false, 2)) != 0 {
		t.Error("an empty text gave lines")
	}
}

func TestCards(t *testing.T) {
	if colourOf("green", "x") != "#22c55e" || colourOf("#A1b2C3", "x") != "#A1b2C3" || colourOf(`red" onload="x`, "fallback") != "fallback" {
		t.Error("colours are names or hex, never anything else")
	}
	svg, err := svgFor(Card{Kind: "status", State: "done", Title: "<b>&", Detail: `"`})
	if err != nil || strings.Contains(svg, "<b>") {
		t.Errorf("cards must escape what they are given: %v", err)
	}
	for _, bad := range []Card{{Kind: "nonsense"}, {Kind: "svg", SVG: "hello"}, {Kind: "status", State: "dancing"}, {Kind: "text"}} {
		if _, err := svgFor(bad); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	cards := []Card{
		{Kind: "status", State: "waiting", Title: "Your turn", Detail: "Permission needed to push to main"},
		{Kind: "value", Value: 12.0, Label: "open PRs", Unit: "today"},
		{Kind: "value", Value: "21.5°", Color: "amber"},
		{Kind: "progress", Percent: 40, Label: "deploying"},
		{Kind: "text", Text: "Lunch at twelve with the whole team"},
	}
	for _, card := range cards {
		svg, err := svgFor(card)
		if err != nil {
			t.Fatalf("%s: %v", card.Kind, err)
		}
		pixels := toPixels(render(t, svg))
		if pixels[0] != 0 {
			t.Error("the corners are outside the round window")
		}
		if !slices.ContainsFunc(pixels, func(p uint16) bool { return p > 0xc000 }) {
			t.Errorf("%s: nothing bright drawn", card.Kind)
		}
	}
}

func TestUpdatesRepaintExactlyWhatChanged(t *testing.T) {
	first := mustDraw(progressCard(Card{Percent: 10, Label: "one"})).pixels
	second := mustDraw(progressCard(Card{Percent: 55, Label: "two"})).pixels
	glass := make([]uint16, Side*Side)
	for i := range glass {
		glass[i] = 0x1234
	}
	apply := func(messages [][]byte) int {
		total := 0
		for _, message := range messages {
			if len(message) > maxMessage {
				t.Fatalf("a message of %d bytes", len(message))
			}
			if err := paintMessage(glass, message); err != nil {
				t.Fatal(err)
			}
			total += len(message)
		}
		return total
	}
	whole := apply(update(nil, first, nil))
	if !slices.Equal(glass, first) {
		t.Fatal("the whole picture did not arrive")
	}
	if whole > Side*Side {
		t.Errorf("a flat card took %d bytes", whole)
	}
	change := apply(update(first, second, nil))
	if !slices.Equal(glass, second) {
		t.Fatal("the change did not arrive")
	}
	if change >= whole {
		t.Errorf("a change (%d bytes) should be smaller than the whole (%d)", change, whole)
	}
	if len(update(second, second, nil)) != 0 {
		t.Error("no change should send nothing")
	}
	// Noise does not compress; it must still arrive intact.
	noise := make([]uint16, Side*Side)
	for i := range noise {
		noise[i] = uint16(i * 7919)
	}
	apply(update(second, noise, nil))
	if !slices.Equal(glass, noise) {
		t.Fatal("noise did not arrive intact")
	}
	for _, bad := range [][]byte{{}, {1, 0, 0, 1}, {3, 0, 0, 1, 1, 0, 0}, {1, 239, 0, 2, 1, 0, 0, 0, 0}, {2, 0, 0, 2, 1, 1, 0, 0}, {2, 0, 0, 1, 1, 0, 0, 0}} {
		if paintMessage(glass, bad) == nil {
			t.Errorf("message %v passed", bad)
		}
	}
}

// A clock the tests set by hand.
type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time      { return c.at }
func (c *fakeClock) add(d time.Duration) { c.at = c.at.Add(d) }
func newFakeClock() *fakeClock           { return &fakeClock{time.Date(2026, 11, 29, 14, 0, 30, 0, time.UTC)} }
func frameSVG(x int) string {
	return wrapSVG(fmt.Sprintf(`<circle cx="%d" cy="120" r="20" fill="red"/>`, x))
}

func TestCardsThatMove(t *testing.T) {
	clock := newFakeClock()
	screen := NewScreen(time.UTC, clock.now)
	changes := func() bool {
		before := screen.frame
		screen.Tick()
		return screen.frame != before
	}
	// A countdown changes once a second, however often it is asked.
	if err := screen.Show(Card{Kind: "timer", Seconds: 3, Label: "Tea"}); err != nil {
		t.Fatal(err)
	}
	clock.add(250 * time.Millisecond)
	if changes() {
		t.Error("the countdown changed within its first second")
	}
	clock.add(800 * time.Millisecond)
	if !changes() {
		t.Error("the countdown did not change after a second")
	}
	// At zero it says so, blinking, and a minute later the clock is back.
	clock.add(2 * time.Second)
	if !changes() {
		t.Error("nothing happened at zero")
	}
	clock.add(500 * time.Millisecond)
	if !changes() {
		t.Error("\"Time's up\" does not blink")
	}
	if screen.Describe().Showing != "timer" {
		t.Error("the timer ended too early")
	}
	clock.add(61 * time.Second)
	screen.Tick()
	if screen.Describe().Showing != "clock" {
		t.Error("the clock did not come back")
	}

	// Frames in a loop, and frames that stop at the last one.
	if err := screen.Show(Card{Kind: "animation", Frames: []string{frameSVG(80), frameSVG(120), frameSVG(160)}, FPS: 2}); err != nil {
		t.Fatal(err)
	}
	first := screen.frame
	clock.add(500 * time.Millisecond)
	if !changes() {
		t.Error("the animation stands still")
	}
	clock.add(time.Second)
	screen.Tick()
	if screen.frame != first {
		t.Error("the loop does not come round")
	}
	no := false
	if err := screen.Show(Card{Kind: "animation", Frames: []string{frameSVG(80), frameSVG(160)}, FPS: 2, Loop: &no}); err != nil {
		t.Fatal(err)
	}
	clock.add(5 * time.Second)
	screen.Tick()
	clock.add(5 * time.Second)
	if changes() {
		t.Error("an animation that does not loop went on")
	}

	// A working status moves its dots; a finished one stands still.
	_ = screen.Show(Card{Kind: "status", State: "working", Title: "Building"})
	clock.add(500 * time.Millisecond)
	if !changes() {
		t.Error("the dots do not move")
	}
	_ = screen.Show(Card{Kind: "status", State: "done", Title: "Built", TTL: 10})
	clock.add(500 * time.Millisecond)
	if changes() {
		t.Error("a finished status moves")
	}

	// A bad card changes nothing.
	for _, bad := range []Card{{Kind: "animation", Frames: []string{frameSVG(1), "nope"}}, {Kind: "timer"}, {Kind: "text", Text: "x", TTL: -1}, {Kind: "animation", Frames: []string{frameSVG(1), frameSVG(2)}, FPS: 99}} {
		if screen.Show(bad) == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	if screen.Describe().Card["title"] != "Built" {
		t.Error("a bad card changed the display")
	}
	// A card's time runs out; then the clock shows, and keeps time.
	clock.add(10 * time.Second)
	screen.Tick()
	if screen.Describe().Showing != "clock" {
		t.Error("the card outlived its time")
	}
	clock.add(300 * time.Millisecond)
	if changes() {
		t.Error("the clock changed within a second")
	}
	clock.add(time.Second)
	if !changes() {
		t.Error("the clock's seconds stand still")
	}
	before := screen.minute
	clock.add(time.Minute)
	if !changes() || screen.minute == before {
		t.Error("the clock's minutes stand still")
	}
}

func TestADisplayIsNotSentMoreThanItCanPaint(t *testing.T) {
	clock := newFakeClock()
	screen := NewScreen(time.UTC, clock.now)
	display := screen.Connect(true, 0)
	take := func() bool {
		select {
		case picture := <-display.out:
			if picture[len(picture)-1][0]&lastFlag == 0 {
				t.Error("the last message of a picture is not marked")
			}
			return true
		default:
			return false
		}
	}
	if !take() {
		t.Fatal("a new display gets the whole picture")
	}
	// Three more pictures while the first is unanswered: nothing is sent.
	for i := 0; i < 3; i++ {
		_ = screen.Show(Card{Kind: "value", Value: float64(i)})
	}
	if take() {
		t.Fatal("a picture was sent before the last was answered")
	}
	// The answer comes: only the newest is sent, the ones between skipped.
	screen.Sent(display)
	if !take() {
		t.Fatal("nothing came after the answer")
	}
	if counts := screen.Describe().Displays[0]; counts.Sent != 2 || counts.Skipped != 2 {
		t.Errorf("sent %d, skipped %d", counts.Sent, counts.Skipped)
	}
	// A display that never answers is not waited for for ever.
	_ = screen.Show(Card{Kind: "value", Value: "x"})
	clock.add(ackPatience + time.Second)
	screen.Tick()
	if !take() {
		t.Error("a silent display blocks its pictures for good")
	}
	// Nor may a display whose connection is stuck hold up anything: its
	// pictures are dropped, and it gets a whole one when it comes back.
	for i := 0; i < 3; i++ {
		_ = screen.Show(Card{Kind: "value", Value: float64(i)})
		clock.add(ackPatience + time.Second)
		screen.Tick() // would hang here if it waited for the display
	}
	if !take() || take() {
		t.Error("a stuck display should have exactly one picture waiting")
	}
	screen.Sent(display)
	if !take() {
		t.Error("a display that came back was sent nothing")
	}
	screen.Disconnect(display)
	_ = screen.Show(Card{Kind: "value", Value: "y"}) // must not panic on the closed channel
}

// player does what a display does with a programme: it keeps the steps and
// paints them one after the other.
type player struct {
	glass         []uint16
	steps         []byte
	size, count   int
	again, loaded bool
	every         time.Duration
}

func (p *player) take(t *testing.T, message []byte) {
	t.Helper()
	switch message[0] &^ lastFlag {
	case modeProgramme:
		p.count = int(message[1])<<8 | int(message[2])
		p.every = time.Duration(int(message[3])<<8|int(message[4])) * time.Millisecond
		p.again = message[5] == 1
		p.size = int(message[6])<<24 | int(message[7])<<16 | int(message[8])<<8 | int(message[9])
		p.steps, p.loaded = nil, false
	case modeData:
		p.steps = append(p.steps, message[1:]...)
	case modePlay:
		if len(p.steps) != p.size {
			t.Fatalf("programme of %d bytes announced, %d sent", p.size, len(p.steps))
		}
		p.loaded = true
	default:
		p.loaded = false // any picture stops the programme
		if err := paintMessage(p.glass, message); err != nil {
			t.Fatal(err)
		}
	}
}

// step paints the programme's nth step (counting on past the end if it
// starts again).
func (p *player) step(t *testing.T, n int) {
	t.Helper()
	at := 0
	for i := 0; ; i++ {
		pieces := int(p.steps[at])<<8 | int(p.steps[at+1])
		at += 2
		for ; pieces > 0; pieces-- {
			size := int(p.steps[at])<<8 | int(p.steps[at+1])
			if i == n%p.count {
				if err := paintMessage(p.glass, p.steps[at+2:at+2+size]); err != nil {
					t.Fatal(err)
				}
			}
			at += 2 + size
		}
		if i == n%p.count {
			return
		}
	}
}

func TestADisplayPlaysAShortAnimationByItself(t *testing.T) {
	clock := newFakeClock()
	screen := NewScreen(time.UTC, clock.now)
	roomy, cramped := screen.Connect(true, 50_000), screen.Connect(true, 10)
	play := &player{glass: make([]uint16, Side*Side)}
	// deliver hands the roomy display what is waiting for it and answers.
	deliver := func() int {
		count := 0
		for {
			select {
			case picture := <-roomy.out:
				for _, message := range picture {
					play.take(t, message)
					count++
				}
				screen.Sent(roomy)
			default:
				return count
			}
		}
	}
	drain := func() int {
		count := 0
		for {
			select {
			case <-cramped.out:
				count++
				screen.Sent(cramped)
			default:
				return count
			}
		}
	}
	deliver()
	drain()

	frames := []string{frameSVG(80), frameSVG(100), frameSVG(120), frameSVG(140)}
	if err := screen.Show(Card{Kind: "animation", Frames: frames, FPS: 20}); err != nil {
		t.Fatal(err)
	}
	deliver()
	drain()
	if !play.loaded || play.count != 4 || !play.again || play.every != 50*time.Millisecond {
		t.Fatalf("the programme arrived as %d steps every %v, again %v, loaded %v", play.count, play.every, play.again, play.loaded)
	}
	pictures := make([][]uint16, len(frames))
	for i, svg := range frames {
		pictures[i] = mustDraw(svg).pixels
	}
	if !slices.Equal(play.glass, pictures[0]) {
		t.Fatal("the display does not show the first picture before it starts")
	}
	// Twice round: every step lands on the right picture.
	for n := 0; n < 8; n++ {
		play.step(t, n)
		if !slices.Equal(play.glass, pictures[(n+1)%4]) {
			t.Fatalf("after step %d the display shows the wrong picture", n)
		}
	}
	// While it plays, the server sends it nothing; the display without the
	// room for it gets picture after picture.
	sentToCramped := 0
	for i := 0; i < 10; i++ {
		clock.add(50 * time.Millisecond)
		screen.Tick()
		if deliver() != 0 {
			t.Fatal("a display that plays by itself was sent something")
		}
		sentToCramped += drain()
	}
	if sentToCramped < 8 {
		t.Errorf("the display without room got only %d pictures", sentToCramped)
	}
	counts := screen.Describe().Displays
	if n := len(counts); n != 2 || counts[0].Playing == counts[1].Playing {
		t.Errorf("one display should play by itself: %+v", counts)
	}
	// It stopped somewhere in the middle. The next card must come out
	// right all the same.
	play.step(t, 8)
	play.step(t, 9)
	if err := screen.Show(Card{Kind: "value", Value: "42"}); err != nil {
		t.Fatal(err)
	}
	deliver()
	if play.loaded {
		t.Error("the programme was not stopped")
	}
	if !slices.Equal(play.glass, screen.frame.pixels) {
		t.Fatal("after the animation, the next card did not come out right")
	}
	// The dots of a working status are a programme too.
	_ = screen.Show(Card{Kind: "status", State: "working", Title: "Building"})
	deliver()
	if !play.loaded || play.count != 3 {
		t.Errorf("working dots: %d steps, loaded %v", play.count, play.loaded)
	}
	// The clock: the rest of its minute is a programme, and the next
	// minute brings the next.
	screen.Clear()
	deliver()
	second := clock.now().Second()
	if !play.loaded || play.count != 59-second || play.again || play.every != time.Second {
		t.Errorf("the clock at second %d: %d steps, loaded %v", second, play.count, play.loaded)
	}
	for n := 0; n < play.count; n++ {
		play.step(t, n)
	}
	clock.add(time.Duration(59-second) * time.Second)
	screen.Tick()
	if !slices.Equal(play.glass, screen.frame.pixels) {
		t.Error("at the end of the minute the display and the server disagree")
	}
	if deliver() != 0 {
		t.Error("the clock was sent something within its minute")
	}
	clock.add(time.Second)
	screen.Tick()
	deliver()
	if !play.loaded || play.count != 59 || !slices.Equal(play.glass, screen.frame.pixels) {
		t.Errorf("the next minute: %d steps, loaded %v", play.count, play.loaded)
	}
	// One that does not start again ends on its last picture.
	no := false
	_ = screen.Show(Card{Kind: "animation", Frames: frames, FPS: 10, Loop: &no})
	deliver()
	if play.count != 3 || play.again {
		t.Errorf("a programme that plays once: %d steps, again %v", play.count, play.again)
	}
	for n := 0; n < 3; n++ {
		play.step(t, n)
	}
	if !slices.Equal(play.glass, pictures[3]) {
		t.Error("it does not end on its last picture")
	}
}

// ---- a pretend display and a pretend Claude, against the real server ----

type client struct {
	conn   net.Conn
	reader *bufio.Reader
}

func dial(t *testing.T, address, path string) (*client, string) {
	t.Helper()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", path)
	reader := bufio.NewReader(conn)
	status, _ := reader.ReadString('\n')
	for {
		line, err := reader.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
		if strings.HasPrefix(line, "Sec-WebSocket-Accept:") && !strings.Contains(line, "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=") {
			t.Errorf("wrong handshake answer: %s", line)
		}
	}
	return &client{conn, reader}, strings.TrimSpace(status)
}

func (c *client) send(text string) {
	frame := []byte{0x81, 0x80 | byte(len(text)), 1, 2, 3, 4}
	for i := 0; i < len(text); i++ {
		frame = append(frame, text[i]^frame[2+i%4])
	}
	_, _ = c.conn.Write(frame)
}

func (c *client) read() (op byte, payload []byte, err error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var head [2]byte
	if _, err := io.ReadFull(c.reader, head[:]); err != nil {
		return 0, nil, err
	}
	size := int(head[1] & 0x7f)
	if size == 126 {
		var long [2]byte
		if _, err := io.ReadFull(c.reader, long[:]); err != nil {
			return 0, nil, err
		}
		size = int(long[0])<<8 | int(long[1])
	}
	payload = make([]byte, size)
	_, err = io.ReadFull(c.reader, payload)
	return head[0] & 0x0f, payload, err
}

func TestDisplayAPIAndToolsTogether(t *testing.T) {
	screen := NewScreen(time.UTC, time.Now)
	web := httptest.NewServer(&server{screen: screen, token: "secret-token-12345", deviceKey: "device-key-123456", logf: func(string, ...any) {}})
	defer web.Close()
	address := strings.TrimPrefix(web.URL, "http://")

	if _, status := dial(t, address, "/device?key=nope"); !strings.Contains(status, "403") {
		t.Errorf("a wrong key got %q", status)
	}
	display, status := dial(t, address, "/device?key=device-key-123456")
	if !strings.Contains(status, "101") {
		t.Fatalf("the display got %q", status)
	}
	defer display.conn.Close()
	glass := make([]uint16, Side*Side)
	// settle paints what arrives until the glass shows what the server holds.
	settle := func() {
		t.Helper()
		for {
			screen.mu.Lock()
			same := slices.Equal(glass, screen.frame.pixels)
			screen.mu.Unlock()
			if same {
				return
			}
			op, payload, err := display.read()
			if err != nil {
				t.Fatalf("the display never showed what the server holds: %v", err)
			}
			if op == opBinary {
				if err := paintMessage(glass, payload); err != nil {
					t.Fatal(err)
				}
				if payload[0]&lastFlag != 0 {
					display.send("ok")
				}
			}
		}
	}
	display.send("hello 2")
	settle() // the clock
	display.send("ping")
	if op, payload, _ := display.read(); op != opText || string(payload) != "pong" {
		t.Errorf("ping got %q", payload)
	}

	call := func(method, path, token, body string) (int, []byte) {
		t.Helper()
		request, _ := http.NewRequest(method, web.URL+path, strings.NewReader(body))
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, data
	}
	if code, _ := call("GET", "/api/screen", "", ""); code != 401 {
		t.Errorf("no token got %d", code)
	}
	if code, _ := call("GET", "/api/screen", "wrong", ""); code != 401 {
		t.Errorf("a wrong token got %d", code)
	}
	code, body := call("POST", "/api/show", "secret-token-12345", `{"kind":"value","value":7,"label":"sevens"}`)
	if code != 200 || !strings.Contains(string(body), `"displays_connected":1`) {
		t.Errorf("show got %d %s", code, body)
	}
	settle()
	if code, _ := call("POST", "/api/show", "secret-token-12345", `{"kind":"what"}`); code != 400 {
		t.Errorf("a bad card got %d", code)
	}
	if code, body := call("GET", "/api/screen.png", "secret-token-12345", ""); code != 200 || !bytes.HasPrefix(body, []byte("\x89PNG")) {
		t.Errorf("the picture got %d", code)
	}

	// Claude's side: the same conversation an MCP client has.
	rpc := func(body string) map[string]any {
		t.Helper()
		code, data := call("POST", "/mcp", "secret-token-12345", body)
		if code != 200 {
			t.Fatalf("mcp got %d %s", code, data)
		}
		var answer map[string]any
		if err := json.Unmarshal(data, &answer); err != nil {
			t.Fatal(err)
		}
		return answer
	}
	started := rpc(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if started["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Errorf("initialize: %v", started)
	}
	if code, _ := call("POST", "/mcp", "secret-token-12345", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 {
		t.Errorf("a notification got %d", code)
	}
	if code, _ := call("GET", "/mcp", "secret-token-12345", ""); code != 405 {
		t.Errorf("GET /mcp got %d", code)
	}
	listed := rpc(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)["result"].(map[string]any)["tools"].([]any)
	var names []string
	for _, entry := range listed {
		names = append(names, entry.(map[string]any)["name"].(string))
	}
	slices.Sort(names)
	if want := "clear get_screen show_animation show_progress show_status show_svg show_text show_timer show_value"; strings.Join(names, " ") != want {
		t.Errorf("tools: %v", names)
	}
	shown := rpc(`{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"show_status","arguments":{"state":"waiting","title":"Your turn"}}}`)
	if text := shown["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]; text != "Shown." || shown["id"] != "a" {
		t.Errorf("show_status: %v", shown)
	}
	settle()
	if screen.Describe().Card["title"] != "Your turn" {
		t.Error("the tool's card is not on the display")
	}
	bad := rpc(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show_svg","arguments":{"svg":"<p>no</p>"}}}`)
	if bad["result"].(map[string]any)["isError"] != true {
		t.Errorf("a bad picture: %v", bad)
	}
	looked := rpc(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_screen"}}`)
	if parts := looked["result"].(map[string]any)["content"].([]any); len(parts) != 2 || parts[1].(map[string]any)["type"] != "image" {
		t.Errorf("get_screen: %v", looked)
	}
	if unknown := rpc(`{"jsonrpc":"2.0","id":5,"method":"resources/list"}`); unknown["error"] == nil {
		t.Error("an unknown method was answered")
	}
	rpc(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"clear","arguments":{}}}`)
	settle()
	if screen.Describe().Showing != "clock" {
		t.Error("clear did not bring the clock back")
	}
}

func TestThePageForPeople(t *testing.T) {
	zone := time.UTC
	screen := NewScreen(zone, time.Now)
	dir := t.TempDir()
	store, err := OpenStore(dir, Settings{Face: "gold"})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := OpenInbox(dir)
	if err != nil {
		t.Fatal(err)
	}
	page := &Page{Code: "4711", Title: "Kerstins Schnatz", Lang: "de", Secret: "secret-token-12345", Store: store, Screen: screen, Zone: zone,
		Faces: []string{"sky", "gold", "parchment"}, Inbox: inbox}
	page.Apply()
	web := httptest.NewServer(&server{screen: screen, token: "secret-token-12345", deviceKey: "device-key-123456", page: page, logf: func(string, ...any) {}})
	defer web.Close()
	cookie, from := "", "203.0.113.7"
	call := func(method, path, body string) (int, string) {
		t.Helper()
		request, _ := http.NewRequest(method, web.URL+path, strings.NewReader(body))
		if method == "POST" {
			request.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			request.Header.Set("Cookie", cookie)
		}
		request.Header.Set("X-Forwarded-For", from)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if set := response.Header.Get("Set-Cookie"); set != "" {
			cookie = strings.SplitN(set, ";", 2)[0]
		}
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(data)
	}
	if code, body := call("GET", "/", ""); code != 200 || !strings.Contains(body, "<title>") {
		t.Errorf("the page itself got %d", code)
	}
	if code, body := call("GET", "/page/hello", ""); code != 200 || !strings.Contains(body, `"inside":false`) || !strings.Contains(body, "Kerstins Schnatz") {
		t.Errorf("hello got %d %s", code, body)
	}

	// Anyone may see what a letter would look like, however odd its words.
	for _, query := range []string{"", "?text=Hallo&from=Florian", "?text=" + strings.Repeat("x", 500) + "&from=%3Cb%3E"} {
		if code, body := call("GET", "/page/preview.png"+query, ""); code != 200 || !strings.HasPrefix(body, "\x89PNG") {
			t.Errorf("the preview %q got %d", query, code)
		}
	}
	if len(inbox.Letters()) != 0 {
		t.Error("a preview was kept as a letter")
	}
	// Anyone may send a letter. They queue up, the oldest showing, and
	// stay until they are read.
	if code, _ := call("POST", "/page/letter", `{"text":"   "}`); code != 400 {
		t.Errorf("an empty letter got %d", code)
	}
	if code, _ := call("POST", "/page/letter", `{"text":"Buy now!","website":"http://spam"}`); code != 200 || len(inbox.Letters()) != 0 {
		t.Errorf("a letter from a machine got %d and was kept: %v", code, inbox.Letters())
	}
	for _, letter := range []string{`{"text":"Frohe Weihnachten, Schwesterherz!","from":"Florian"}`, `{"text":"Wann kommst du?","from":"Mama"}`, `{"text":"Ohne Absender"}`} {
		if code, body := call("POST", "/page/letter", letter); code != 200 {
			t.Errorf("a letter got %d %s", code, body)
		}
	}
	if described := screen.Describe(); described.Showing != "letter" || described.Card["text"] != "Frohe Weihnachten, Schwesterherz!" {
		t.Errorf("the oldest letter is not on the display: %+v", described)
	}
	// One sender cannot fill the box; another still gets through.
	for i := 0; i < lettersEach; i++ {
		call("POST", "/page/letter", `{"text":"und noch einer"}`)
	}
	if code, _ := call("POST", "/page/letter", `{"text":"zu viel"}`); code != 429 {
		t.Errorf("a letter too many got %d", code)
	}
	from = "203.0.113.8"
	if code, _ := call("POST", "/page/letter", `{"text":"von woanders"}`); code != 200 {
		t.Errorf("another sender's letter got %d", code)
	}
	waiting := len(inbox.Letters())

	// Nothing else without the code, and the code is not to be guessed.
	for _, path := range []string{"/page/state", "/page/screen.png", "/page/face.png?name=gold"} {
		if code, _ := call("GET", path, ""); code != 401 {
			t.Errorf("%s without the code got %d", path, code)
		}
	}
	for _, post := range []string{"/page/read", "/page/face", "/page/marks", "/page/countdown"} {
		if code, _ := call("POST", post, `{}`); code != 401 {
			t.Errorf("%s without the code got %d", post, code)
		}
	}
	for i := 0; i < wrongCodes; i++ {
		if code, _ := call("POST", "/page/login", `{"code":"0000"}`); code != 403 {
			t.Fatalf("wrong code number %d got %d", i+1, code)
		}
	}
	if code, _ := call("POST", "/page/login", `{"code":"4711"}`); code != 429 {
		t.Errorf("after too many wrong codes the right one got %d", code)
	}
	page.closedUntil = time.Time{}
	if code, body := call("POST", "/page/login", `{"code":"4711"}`); code != 200 || !strings.Contains(body, `"face":"gold"`) || !strings.Contains(body, "Wann kommst du?") || cookie == "" {
		t.Fatalf("the right code got %d %s", code, body)
	}
	// A form on another site cannot post here.
	request, _ := http.NewRequest("POST", web.URL+"/page/read", strings.NewReader("x=1"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Cookie", cookie)
	if response, _ := http.DefaultClient.Do(request); response.StatusCode != 415 {
		t.Errorf("a form post got %d", response.StatusCode)
	}

	// Reading a letter brings the next; they survive a restart; reading
	// the last brings the clock back.
	if kept, _ := OpenInbox(dir); len(kept.Letters()) != waiting {
		t.Errorf("after a restart %d letters of %d", len(kept.Letters()), waiting)
	}
	first := inbox.Letters()[0]
	if code, _ := call("POST", "/page/read", `{"id":"`+first.ID+`"}`); code != 200 {
		t.Errorf("reading a letter got %d", code)
	}
	if described := screen.Describe(); described.Card["text"] != "Wann kommst du?" || len(inbox.Letters()) != waiting-1 {
		t.Errorf("after reading one, the display shows %+v", described.Card)
	}
	if code, body := call("GET", "/page/screen.png", ""); code != 200 || !strings.HasPrefix(body, "\x89PNG") {
		t.Errorf("the picture got %d", code)
	}
	if code, _ := call("POST", "/page/read", `{}`); code != 200 || len(inbox.Letters()) != 0 || screen.Describe().Showing != "clock" {
		t.Errorf("after reading all: %d letters, showing %s", len(inbox.Letters()), screen.Describe().Showing)
	}

	// The face, the colour of the seconds and the countdown are kept.
	if code, _ := call("POST", "/page/face", `{"face":"helm"}`); code != 400 {
		t.Errorf("a face that is not offered got %d", code)
	}
	if code, _ := call("POST", "/page/face", `{"face":"nonsense"}`); code != 400 {
		t.Errorf("an unknown face got %d", code)
	}
	before := screen.frame
	if code, body := call("POST", "/page/face", `{"face":"parchment"}`); code != 200 || !strings.Contains(body, `"face":"parchment"`) || screen.frame == before {
		t.Errorf("choosing a face got %d %s", code, body)
	}
	for _, bad := range []string{`{"colour":"red"}`, `{"colour":"#12"}`, `{"colour":"#gggggg"}`} {
		if code, _ := call("POST", "/page/marks", bad); code != 400 {
			t.Errorf("the colour %s got %d", bad, code)
		}
	}
	before = screen.frame
	if code, body := call("POST", "/page/marks", `{"colour":"#2fa36b"}`); code != 200 || !strings.Contains(body, `"marks":"#2fa36b"`) || screen.frame == before {
		t.Errorf("choosing a colour got %d %s", code, body)
	}
	if code, _ := call("POST", "/page/countdown", `{"label":"Weihnachten","date":"morgen"}`); code != 400 {
		t.Errorf("a bad date got %d", code)
	}
	if code, _ := call("POST", "/page/countdown", `{"label":"Weihnachten","date":"2026-12-24"}`); code != 200 {
		t.Errorf("a countdown got %d", code)
	}
	if code, _ := call("POST", "/page/place", `{"name":"Nowhere","lat":123,"lon":0}`); code != 400 {
		t.Errorf("a place off the globe got %d", code)
	}
	if code, body := call("POST", "/page/place", `{"name":"Penzberg","lat":47.75,"lon":11.38}`); code != 200 || !strings.Contains(body, `"place":"Penzberg"`) {
		t.Errorf("setting the place got %d %s", code, body)
	}
	again, err := OpenStore(dir, Settings{Face: "gold"})
	if err != nil || again.Get() != (Settings{Face: "parchment", Welcomed: true, Marks: "#2fa36b", CountdownLabel: "Weihnachten", CountdownDate: "2026-12-24", Place: Place{Name: "Penzberg", Lat: 47.75, Lon: 11.38}}) {
		t.Errorf("after a restart: %+v %v", again.Get(), err)
	}
	// Claude's and the scripts' doors are still shut to the page's cookie.
	if code, _ := call("GET", "/api/screen", ""); code != 401 {
		t.Errorf("the API with the page's cookie got %d", code)
	}
	// Leaving shuts the door again.
	call("POST", "/page/logout", `{}`)
	cookie = ""
	if code, _ := call("GET", "/page/state", ""); code != 401 {
		t.Errorf("after leaving, the state got %d", code)
	}
}

func TestCountdownAndFaces(t *testing.T) {
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	for _, c := range []struct{ date, lang, want string }{
		{"2026-12-24", "de", "noch 8 Tage bis Weihnachten"},
		{"2026-12-17", "de", "noch 1 Tag bis Weihnachten"},
		{"2026-12-16", "de", "heute: Weihnachten"},
		{"2026-12-15", "de", ""},
		{"2026-12-24", "", "8 days to Weihnachten"},
		{"", "de", ""},
		{"nonsense", "de", ""},
	} {
		if got := countdownNote(Settings{CountdownLabel: "Weihnachten", CountdownDate: c.date}, c.lang, now); got != c.want {
			t.Errorf("%s in %q: got %q, want %q", c.date, c.lang, got, c.want)
		}
	}
	// Every face draws, lights its marks only inside their boxes (which is
	// what lets a minute be pieced together), and survives odd input.
	for _, name := range faceNames {
		if name == "sky" {
			continue // drawn as a loop; see TestTheEnchantedCeiling
		}
		face := faces[name]
		none := toPixels(render(t, face(now, -1, "de", "<b>&", "")))
		all := toPixels(render(t, face(now, 59, "de", "<b>&", "")))
		changed := 0
		for i := range none {
			if none[i] == all[i] {
				continue
			}
			changed++
			x, y := i%Side, i/Side
			near := false
			for second := 0; second < 60 && !near; second++ {
				px, py := podAt(second)
				near = x >= int(px)-5 && x < int(px)+6 && y >= int(py)-5 && y < int(py)+6
			}
			if !near {
				t.Fatalf("face %s: lighting the marks changes the pixel at %d, %d, outside every mark's box", name, x, y)
			}
		}
		if changed < 200 {
			t.Errorf("face %s: its marks hardly show (%d pixels)", name, changed)
		}
	}
	for _, name := range faceNames {
		if name == "sky" {
			continue
		}
		own := toPixels(render(t, faces[name](now, 30, "de", "", "")))
		other := toPixels(render(t, faces[name](now, 30, "de", "", "#ff00ff")))
		if slices.Equal(own, other) {
			t.Errorf("face %s: a colour for its marks changes nothing", name)
		}
	}
	// A letter of the greatest length still fits, with a name and more
	// waiting, and with a seal of one's own.
	long := strings.Repeat("Schmetterlinge ", 5)[:maxLetter]
	plainLetter := toPixels(render(t, letterCard(Card{Text: long, From: "Florian", More: 3, Lang: "de"})))
	badges = OpenBadges("")
	seal := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range seal.Pix {
		seal.Pix[i] = []uint8{0, 0, 255, 255}[i%4]
	}
	var sealed bytes.Buffer
	_ = png.Encode(&sealed, seal)
	if err := badges.Set("seal", sealed.Bytes()); err != nil {
		t.Error(err)
	}
	withSeal := render(t, letterCard(Card{Text: long, From: "Florian", More: 3, Lang: "de"}))
	badges = nil
	if !near(withSeal.RGBAAt(120, 40), 0, 0, 255) || slices.Equal(plainLetter, toPixels(withSeal)) {
		t.Error("a seal of one's own is not on the letter")
	}
	if _, err := svgFor(Card{Kind: "letter", Text: "Frohe Weihnachten!", From: "<Florian>", More: 2, Lang: "de"}); err != nil {
		t.Error(err)
	}
}

func TestTheEnchantedCeiling(t *testing.T) {
	// A pretend weather service.
	asked := ""
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		if strings.HasPrefix(r.URL.Path, "/search") {
			io.WriteString(w, `{"results":[{"name":"Penzberg","latitude":47.75,"longitude":11.38,"admin1":"Bayern","country":"Deutschland"}]}`)
			return
		}
		io.WriteString(w, `{"utc_offset_seconds":3600,"current":{"temperature_2m":-2.4,"weather_code":73,"is_day":0,"cloud_cover":90},
			"daily":{"sunrise":["2026-12-24T08:01"],"sunset":["2026-12-24T16:24"]}}`)
	}))
	defer service.Close()
	weather := &Weather{Forecast: service.URL + "/forecast", Search: service.URL + "/search", Client: service.Client()}
	if weather.Sky().Known {
		t.Error("weather before any was fetched")
	}
	if err := weather.Fetch(context.Background(), Place{Name: "Penzberg", Lat: 47.75, Lon: 11.38}); err != nil {
		t.Fatal(err)
	}
	sky := weather.Sky()
	if !sky.Known || sky.snow() != 2 || sky.Day || sky.Clouds != 0.9 || sky.Sunrise.UTC().Hour() != 7 || !strings.Contains(asked, "latitude=47.75") {
		t.Errorf("the weather was read as %+v (asked %s)", sky, asked)
	}
	places, err := weather.Places(context.Background(), "Penz", "de")
	if err != nil || len(places) != 1 || places[0].Region != "Bayern, Deutschland" {
		t.Errorf("places: %+v %v", places, err)
	}

	// The ceiling under every kind of sky: a loop small enough for a
	// display to play by itself.
	at := time.Date(2026, 12, 24, 22, 30, 0, 0, time.UTC)
	for _, code := range []int{0, 2, 3, 45, 61, 65, 71, 75, 95} {
		for _, hour := range []int{3, 8, 13, 16} {
			now := time.Date(2026, 12, 24, hour, 5, 0, 0, time.UTC)
			s := Sky{Known: true, Code: code, Day: hour > 8 && hour < 16, Clouds: float64(code%4) / 3, Sunrise: at.Add(-14 * time.Hour), Sunset: at.Add(-6 * time.Hour)}
			pictures := skyPictures(now, s, "de", "noch 3 Tage bis <Silvester>")
			frames := make([]*Frame, len(pictures))
			for i, svg := range pictures {
				frames[i] = mustDraw(svg)
			}
			if size := len(newProgramme(frames, time.Second/skyFPS, true).steps); size > 80_000 {
				t.Errorf("weather %d at %d h: a loop of %d bytes is too much for a display", code, hour, size)
			}
		}
	}
	if phase := moonPhase(time.Date(2026, 12, 24, 1, 28, 0, 0, time.UTC)); math.Abs(phase-0.5) > 0.03 {
		t.Errorf("the full moon of 24 December 2026 came out as phase %.2f", phase)
	}

	// As the clock's face it plays by itself, and a new minute or new
	// weather brings a new loop.
	clock := newFakeClock()
	screen := NewScreen(time.UTC, clock.now)
	screen.SkyNow = weather.Sky
	display := screen.Connect(true, 96_000)
	<-display.out
	screen.Sent(display)
	screen.SetClock("sky", "de", "", nil)
	play := &player{glass: make([]uint16, Side*Side)}
	take := func() bool {
		select {
		case picture := <-display.out:
			for _, message := range picture {
				play.take(t, message)
			}
			screen.Sent(display)
			return true
		default:
			return false
		}
	}
	if !take() || !play.loaded || play.count != skyFrames || !play.again {
		t.Fatalf("the ceiling arrived as %d steps, loaded %v, again %v", play.count, play.loaded, play.again)
	}
	clock.add(3 * time.Second)
	screen.Tick()
	if take() {
		t.Error("the ceiling was sent again within its minute")
	}
	screen.Refresh()
	if !take() || !play.loaded {
		t.Error("new weather brought no new loop")
	}
	clock.add(time.Minute)
	screen.Tick()
	if !take() {
		t.Error("a new minute brought no new loop")
	}
}

func TestBadges(t *testing.T) {
	dir := t.TempDir()
	badges = OpenBadges(dir)
	defer func() { badges = nil }()
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	plain := toPixels(render(t, faces["scarlet"](now, 10, "de", "", "")))
	// A green square as a crest.
	crest := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for i := range crest.Pix {
		crest.Pix[i] = []uint8{0, 255, 0, 255}[i%4]
	}
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, crest)
	if err := badges.Set("scarlet", encoded.Bytes()); err != nil {
		t.Fatal(err)
	}
	if badges.Set("scarlet", []byte("not a picture")) == nil || badges.Set("sky", encoded.Bytes()) == nil || badges.Set("../x", encoded.Bytes()) == nil {
		t.Error("something that is not a badge for a face passed")
	}
	with := render(t, faces["scarlet"](now, 10, "de", "", ""))
	if !near(with.RGBAAt(120, 60), 0, 255, 0) {
		t.Errorf("the badge is not on the face: %v", with.RGBAAt(120, 60))
	}
	if slices.Equal(plain, toPixels(with)) {
		t.Error("the face did not change")
	}
	// Kept small, and over a restart; and it goes when it is taken away.
	if kept := OpenBadges(dir).For("scarlet"); kept == "" || len(kept) > 20_000 {
		t.Errorf("after a restart the badge is %d bytes", len(kept))
	}
	if err := badges.Set("scarlet", nil); err != nil || badges.For("scarlet") != "" || OpenBadges(dir).For("scarlet") != "" {
		t.Error("the badge did not go away")
	}
	if !slices.Equal(plain, toPixels(render(t, faces["scarlet"](now, 10, "de", "", "")))) {
		t.Error("without its badge the face is not as it was")
	}
}

func TestTheNews(t *testing.T) {
	feeds := map[string]string{
		"/a": `<rss><channel><item><title>Wetter: Schnee bis ins Flachland</title></item><item><title>Podcast: Auf den Punkt</title></item><item><title>tagesschau 20:00 Uhr</title></item><item><title>tagesthemen</title></item><item><title> Zweite   Meldung </title></item></channel></rss>`,
		"/b": `<feed><entry><title>Aus dem anderen Blatt</title></entry><entry><title>Wetter: Schnee bis ins Flachland</title></entry></feed>`,
	}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := feeds[r.URL.Path]; ok {
			io.WriteString(w, body)
			return
		}
		http.NotFound(w, r)
	}))
	defer service.Close()
	paper := &News{Feed: service.URL + "/a, " + service.URL + "/b," + service.URL + "/gone", Client: service.Client()}
	if paper.Headline(time.Now()) != "" || (*News)(nil).Headline(time.Now()) != "" {
		t.Error("news before any was fetched")
	}
	if err := paper.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	// One from each in turn, nothing twice, and nothing that is not news.
	if want := []string{"Wetter: Schnee bis ins Flachland", "Aus dem anderen Blatt", "Zweite Meldung"}; !slices.Equal(paper.headlines, want) {
		t.Errorf("headlines: %q", paper.headlines)
	}
	first := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	if paper.Headline(first) == paper.Headline(first.Add(time.Minute)) || paper.Headline(first) != paper.Headline(first.Add(3*time.Minute)) {
		t.Error("the headlines do not take turns by the minute")
	}
	if err := (&News{Feed: service.URL + "/gone", Client: service.Client()}).Fetch(context.Background()); err == nil {
		t.Error("a feed that is not there gave no error")
	}
	// Only what comes in after the first reading is new, and it is handed
	// on oldest first.
	var came []string
	paper.OnNew = func(headline string) { came = append(came, headline) }
	if _ = paper.Fetch(context.Background()); len(came) != 0 {
		t.Errorf("nothing changed, yet new: %q", came)
	}
	feeds["/a"] = `<rss><channel><item><title>Ganz neu</title></item><item><title>Auch neu</title></item><item><title>Wetter: Schnee bis ins Flachland</title></item></channel></rss>`
	if _ = paper.Fetch(context.Background()); !slices.Equal(came, []string{"Auch neu", "Ganz neu"}) {
		t.Errorf("new headlines: %q", came)
	}
	// On the display it stays ten minutes; a waiting letter comes first,
	// and it can be switched off.
	clock := newFakeClock()
	screen := NewScreen(time.UTC, clock.now)
	store, _ := OpenStore("", Settings{Face: "gold"})
	inbox, _ := OpenInbox("")
	page := &Page{Lang: "de", Store: store, Screen: screen, Zone: time.UTC, Inbox: inbox}
	page.Bulletin("Ganz neu")
	if described := screen.Describe(); described.Showing != "news" || described.Card["text"] != "Ganz neu" {
		t.Errorf("the headline is not on the display: %+v", described)
	}
	clock.add(bulletinFor - time.Second)
	screen.Tick()
	if screen.Describe().Showing != "news" {
		t.Error("the headline went too early")
	}
	clock.add(2 * time.Second)
	screen.Tick()
	if screen.Describe().Showing != "clock" {
		t.Error("the headline outstayed its ten minutes")
	}
	_ = inbox.Add("Florian", "Hallo", "x", time.Now())
	page.ShowPost()
	page.Bulletin("Noch eine")
	if screen.Describe().Showing != "letter" {
		t.Error("a headline pushed a waiting letter aside")
	}
	_ = inbox.Read("")
	page.ShowPost()
	_, _ = store.Change(func(s *Settings) error { s.NoBulletins = true; return nil })
	page.Bulletin("Unerwünscht")
	if screen.Describe().Showing != "clock" {
		t.Error("a headline showed although they are switched off")
	}
	// On the face: with a headline, with a very long one, and with none.
	old := news
	defer func() { news = old }()
	for _, headlines := range [][]string{paper.headlines, {strings.Repeat("Sehr lange Schlagzeile ", 12)}, nil} {
		news = &News{headlines: headlines}
		if pixels := toPixels(render(t, paperFace(first, 10, "de", "", ""))); !slices.ContainsFunc(pixels, func(p uint16) bool { return p < 0x3000 && p != 0 }) {
			t.Error("the paper prints nothing dark")
		}
	}
}

func TestTheWayToThePage(t *testing.T) {
	// A QR code is a square with the three corner marks in place.
	code, err := QRCode("https://example.com/#1234")
	if err != nil || len(code) != 25 || !code[0][0] || code[1][1] || !code[3][3] || !code[0][24] || !code[24][0] || code[7][7] {
		t.Fatalf("the code for a short address: %d modules, %v", len(code), err)
	}
	if _, err := QRCode(strings.Repeat("x", 200)); err == nil {
		t.Error("a text too long for a code passed")
	}
	// Until someone has come with the code, the display shows the way.
	screen := NewScreen(time.UTC, time.Now)
	dir := t.TempDir()
	store, _ := OpenStore(dir, Settings{Face: "gold"})
	inbox, _ := OpenInbox(dir)
	page := &Page{Code: "0910", Lang: "de", Secret: "secret-token-12345", Store: store, Screen: screen, Zone: time.UTC, Inbox: inbox, URL: "https://snitch.example"}
	page.Apply()
	page.ShowPost()
	web := httptest.NewServer(&server{screen: screen, token: "secret-token-12345", deviceKey: "device-key-123456", page: page, logf: func(string, ...any) {}})
	defer web.Close()
	post := func(path, body, bearer string) int {
		request, _ := http.NewRequest("POST", web.URL+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if described := screen.Describe(); described.Showing != "qr" || described.Card["text"] != "https://snitch.example/#0910" {
		t.Fatalf("the display does not show the way: %+v", described)
	}
	// A letter and a headline wait their turn behind it.
	post("/page/letter", `{"text":"Willkommen!","from":"Florian"}`, "")
	page.Bulletin("Nachricht")
	if screen.Describe().Showing != "qr" {
		t.Error("something pushed the way aside")
	}
	if post("/page/login", `{"code":"1111"}`, "") != 403 || screen.Describe().Showing != "qr" {
		t.Error("a wrong code ended the welcome")
	}
	// The right code ends it, for good, and the letter is next.
	if post("/page/login", `{"code":"0910"}`, "") != 200 || screen.Describe().Showing != "letter" {
		t.Errorf("after the code the display shows %s", screen.Describe().Showing)
	}
	if again, _ := OpenStore(dir, Settings{}); !again.Get().Welcomed {
		t.Error("the welcome is not remembered")
	}
	// It can be made as new again, by whoever has the token.
	if post("/api/welcome", `{}`, "") != 401 {
		t.Error("anyone could bring the welcome back")
	}
	if post("/api/welcome", `{}`, "secret-token-12345") != 200 || screen.Describe().Showing != "qr" {
		t.Error("the welcome did not come back")
	}
}
