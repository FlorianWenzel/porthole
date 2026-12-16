package main

// What is on the display right now, and the displays that are connected.
//
// Whoever wants to show something hands in a card. With nothing to show, or
// when a card's time is up, the display goes back to being a clock.
//
// Some cards move: a countdown, a few frames in a loop, the dots of a
// "working" status. The display knows nothing of that; the server draws the
// next picture when it is due and sends what changed.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	stddraw "image/draw"
	"image/png"
	"sync"
	"time"
)

const (
	maxFrames = 120
	// After a countdown ends, "Time's up" blinks this long.
	timeupFor = 60 * time.Second
	// A display that does not say "ok" within this time gets the next
	// picture anyway.
	ackPatience = 3 * time.Second
)

// A Frame is one finished picture.
type Frame struct {
	picture *image.RGBA
	pixels  []uint16
}

// PNG gives the picture as people (and Claude) can look at it.
func (f *Frame) PNG() []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, f.picture)
	return out.Bytes()
}

func drawFrame(svg string) (*Frame, error) {
	picture, err := RenderSVG(svg)
	if err != nil {
		return nil, err
	}
	return &Frame{picture, toPixels(picture)}, nil
}

func mustDraw(svg string) *Frame {
	frame, err := drawFrame(svg)
	if err != nil {
		panic(err) // the server's own cards always render
	}
	return frame
}

// A motion is how a card changes by itself.
type motion struct {
	every time.Duration
	draw  func(now time.Time) *Frame // nil when the card is over
	// The same as something a display can play by itself, if it can be:
	// either made once, or made for the moment it is asked for.
	programme *programme
	live      func(now time.Time) *programme
	// Tells one motion from the next.
	id uint64
}

// A Display is one connected display.
type Display struct {
	// out carries one picture's messages at a time to the connection.
	out chan [][]byte
	// acks: the display says "ok" when it has painted a picture.
	acks bool
	// capacity is the longest programme the display can hold, in bytes.
	capacity int
	// playing is the programme the display is playing by itself (and
	// playingID the motion it belongs to), and unknown the pixels of which
	// the server no longer knows the colour.
	playing   *programme
	playingID uint64
	unknown   []bool
	shown     []uint16
	busy      bool
	busySince time.Time
	stale     bool
	sent      int
	skipped   int
}

type Screen struct {
	mu       sync.Mutex
	zone     *time.Location
	now      func() time.Time
	displays map[*Display]struct{}
	card     *Card // nil: the clock
	shownAt  time.Time
	expires  time.Time // zero: never
	motion   *motion
	drawnAt  time.Time
	frame    *Frame
	minute   int // the minute the clock shows
	// How the clock looks: which face, in which language, and a short
	// line under the date, if any. Change them with SetClock.
	Face string
	Lang string
	Note func(now time.Time) string
	// The weather, for the face that shows it.
	SkyNow func() Sky
	// A colour of one's own for the marks that count the seconds; "": the
	// face's.
	Marks string

	motions uint64
	onceKey string
	onceWas *Frame
}

func NewScreen(zone *time.Location, now func() time.Time) *Screen {
	s := &Screen{zone: zone, now: now, displays: map[*Display]struct{}{}}
	s.clock()
	return s
}

// Show shows a card. If it is not a valid one, the display stays as it was.
func (s *Screen) Show(card Card) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if card.TTL < 0 || card.TTL > 86400 {
		return errors.New("ttl_seconds must be between 1 and 86400")
	}
	now := s.now()
	move, first, err := s.motionFor(card, now)
	if err != nil {
		return err
	}
	if move == nil {
		svg, err := svgFor(card)
		if err != nil {
			return err
		}
		if first, err = drawFrame(svg); err != nil {
			return err
		}
	}
	if move != nil {
		s.motions++
		move.id = s.motions
	}
	s.card, s.shownAt, s.motion, s.drawnAt = &card, now, move, now
	s.expires = time.Time{}
	if card.TTL > 0 {
		s.expires = now.Add(time.Duration(card.TTL * float64(time.Second)))
	}
	s.put(first)
	return nil
}

// motionFor says how a card moves, if it does, and gives its first
// picture. Everything that can be wrong with the card is found here,
// before anything on the display changes.
func (s *Screen) motionFor(card Card, start time.Time) (*motion, *Frame, error) {
	switch {
	case card.Kind == "timer":
		if card.Seconds < 1 || card.Seconds > 86400 {
			return nil, nil, errors.New("seconds must be between 1 and 86400")
		}
		ends := start.Add(time.Duration(card.Seconds * float64(time.Second)))
		s.onceKey = ""
		move := &motion{every: 100 * time.Millisecond, draw: func(now time.Time) *Frame {
			left := ends.Sub(now)
			if left > 0 {
				c := card
				c.left = left.Seconds()
				return s.once(fmt.Sprintf("timer %d", int(left.Seconds()+0.999)), func() string { return timerCard(c) })
			}
			if -left > timeupFor {
				return nil
			}
			c := card
			c.step = int(-left / (500 * time.Millisecond))
			return s.once(fmt.Sprintf("timeup %d", c.step%2), func() string { return timeupCard(c) })
		}}
		return move, move.draw(start), nil

	case card.Kind == "animation":
		fps := card.FPS
		if fps == 0 {
			fps = 4
		}
		if len(card.Frames) < 2 {
			return nil, nil, errors.New("frames must be a list of at least two SVG documents")
		}
		if len(card.Frames) > maxFrames {
			return nil, nil, fmt.Errorf("at most %d frames", maxFrames)
		}
		if fps < 0.2 || fps > 30 {
			return nil, nil, errors.New("fps must be between 0.2 and 30")
		}
		total := 0
		for _, frame := range card.Frames {
			total += len(frame)
		}
		if total > 2_000_000 {
			return nil, nil, errors.New("the frames are too large together (2 MB at most)")
		}
		// Drawn once, here; a bad frame is reported with its number.
		drawn := make([]*Frame, len(card.Frames))
		for i, source := range card.Frames {
			svg, err := svgFor(Card{Kind: "svg", SVG: source})
			if err == nil {
				drawn[i], err = drawFrame(svg)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("frame %d: %v", i+1, err)
			}
		}
		loop := card.Loop == nil || *card.Loop
		every := time.Duration(float64(time.Second) / fps)
		move := &motion{every: every, programme: newProgramme(drawn, every, loop), draw: func(now time.Time) *Frame {
			step := int(now.Sub(start).Seconds()*fps + 0.001)
			if loop {
				return drawn[step%len(drawn)]
			}
			return drawn[min(step, len(drawn)-1)]
		}}
		return move, drawn[0], nil

	case card.Kind == "status" && (card.State == "" || card.State == "working"):
		var drawn [3]*Frame
		for step := range drawn {
			c := card
			c.step = step
			svg, err := svgFor(c)
			if err != nil {
				return nil, nil, err
			}
			if step == 0 {
				svg = statusCard(c) // step 0 means "the first dot", not "all"
			}
			var err2 error
			if drawn[step], err2 = drawFrame(svg); err2 != nil {
				return nil, nil, err2
			}
		}
		const every = 500 * time.Millisecond
		move := &motion{every: every, programme: newProgramme(drawn[:], every, true), draw: func(now time.Time) *Frame {
			return drawn[int(now.Sub(start)/every)%3]
		}}
		return move, drawn[0], nil
	}
	return nil, nil, nil
}

// once draws a card, unless it is the one drawn last (a countdown is asked
// several times a second, but changes once).
func (s *Screen) once(key string, svg func() string) *Frame {
	if s.onceKey != key {
		s.onceKey, s.onceWas = key, mustDraw(svg())
	}
	return s.onceWas
}

// Refresh draws the clock again if it is what is showing: the weather has
// changed, say.
func (s *Screen) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.card == nil {
		s.clock()
	}
}

// SetClock changes how the clock looks; it shows at once if the clock is
// what is showing.
func (s *Screen) SetClock(face, lang, marks string, note func(now time.Time) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Face, s.Lang, s.Marks, s.Note = face, lang, marks, note
	if s.card == nil {
		s.clock()
	}
}

// Clear brings the clock back.
func (s *Screen) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clear()
}

func (s *Screen) clear() {
	s.card, s.expires, s.shownAt = nil, time.Time{}, s.now()
	s.clock()
}

// clock shows the clock for the minute that is now. Its seconds move: the
// sixty pictures of the minute are drawn here, and a display with room for
// them plays the rest of the minute by itself.
func (s *Screen) clock() {
	now := s.now().In(s.zone)
	s.minute = now.Hour()*60 + now.Minute()
	start := now.Add(-time.Duration(now.Second())*time.Second - time.Duration(now.Nanosecond()))
	// Two pictures are drawn, with no dot lit and with all of them; the
	// sixty of the minute are pieced together from the two.
	note := ""
	if s.Note != nil {
		note = s.Note(now)
	}
	if s.Face == "sky" {
		// The enchanted ceiling: a short loop that never stops, drawn anew
		// with every minute and whatever the weather is by then.
		sky := Sky{}
		if s.SkyNow != nil {
			sky = s.SkyNow()
		}
		pictures := skyPictures(now, sky, s.Lang, note)
		drawn := make([]*Frame, len(pictures))
		for i, svg := range pictures {
			drawn[i] = mustDraw(svg)
		}
		const every = time.Second / skyFPS
		began := s.now()
		s.motions++
		s.motion = &motion{
			id:        s.motions,
			every:     every,
			programme: newProgramme(drawn, every, true),
			draw:      func(now time.Time) *Frame { return drawn[int(now.Sub(began)/every)%len(drawn)] },
		}
		s.drawnAt = began
		s.put(drawn[0])
		return
	}
	face, ok := faces[s.Face]
	if !ok {
		face = helmFace
	}

	none, all := mustDraw(face(start, -1, s.Lang, note, s.Marks)).picture, mustDraw(face(start, 59, s.Lang, note, s.Marks)).picture
	var seconds [60]*Frame
	picture := none
	for i := range seconds {
		next := image.NewRGBA(picture.Bounds())
		copy(next.Pix, picture.Pix)
		x, y := podAt(i)
		around := image.Rect(int(x)-5, int(y)-5, int(x)+6, int(y)+6)
		stddraw.Draw(next, around, all, around.Min, stddraw.Src)
		picture = next
		seconds[i] = &Frame{next, toPixels(next)}
	}
	second := func(now time.Time) int { return max(0, min(int(now.Sub(start)/time.Second), 59)) }
	s.motions++
	s.motion = &motion{
		id:    s.motions,
		every: 50 * time.Millisecond,
		draw:  func(now time.Time) *Frame { return seconds[second(now)] },
		live:  func(now time.Time) *programme { return newProgramme(seconds[second(now):], time.Second, false) },
	}
	s.drawnAt = s.now()
	s.put(seconds[now.Second()])
}

// Tick does whatever is due: the next picture of a card that moves, the end
// of a card, the clock's next minute, a display that never answered. It is
// called many times a second.
func (s *Screen) Tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	switch {
	case s.card != nil && !s.expires.IsZero() && !now.Before(s.expires):
		s.clear()
	case s.card == nil && func() bool { local := now.In(s.zone); return local.Hour()*60+local.Minute() != s.minute }():
		s.clock()
	case s.motion != nil && now.Sub(s.drawnAt) >= s.motion.every:
		s.drawnAt = now
		frame := s.motion.draw(now)
		if frame == nil {
			s.clear()
		} else if frame != s.frame {
			s.put(frame)
		}
	}
	for d := range s.displays {
		if d.busy && d.acks && now.Sub(d.busySince) > ackPatience {
			s.done(d)
		}
	}
}

func (s *Screen) put(frame *Frame) {
	s.frame = frame
	for d := range s.displays {
		s.bring(d)
	}
}

// Connect adds a display. Whoever calls it must send what arrives on the
// display's channel, one picture (a list of messages) at a time, and call
// Sent after each if the display does not acknowledge pictures itself.
// `capacity` is the longest programme the display can play by itself.
func (s *Screen) Connect(acks bool, capacity int) *Display {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !acks {
		capacity = 0
	}
	d := &Display{out: make(chan [][]byte, 1), acks: acks, capacity: capacity}
	s.displays[d] = struct{}{}
	s.bring(d)
	return d
}

func (s *Screen) Disconnect(d *Display) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.displays[d]; ok {
		delete(s.displays, d)
		close(d.out)
	}
}

// Sent says that a picture has left for (or, with acks, been painted by) a
// display, which is then ready for the next.
func (s *Screen) Sent(d *Display) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done(d)
}

func (s *Screen) done(d *Display) {
	if _, ok := s.displays[d]; !ok || !d.busy {
		return
	}
	d.busy = false
	if d.stale {
		d.stale = false
		s.bring(d)
	}
}

// bring brings a display up to date. While one picture is still on its way,
// a newer one waits, and only the newest is sent: a display that cannot
// keep up with an animation skips pictures instead of falling behind.
//
// If what is showing is an animation the display can hold, it is sent once,
// whole, and the display plays it by itself from then on.
func (s *Screen) bring(d *Display) {
	if d.playing != nil && s.motion != nil && d.playingID == s.motion.id {
		return // it needs nothing from us
	}
	if d.busy {
		if d.stale {
			d.skipped++
		}
		d.stale = true
		return
	}
	if d.playing != nil {
		// Whatever it was playing stops with the next message; where it
		// stopped, nobody knows.
		d.shown, d.unknown, d.playing = d.playing.first.pixels, d.playing.touched, nil
	}
	var wanted *programme
	if s.motion != nil && d.capacity > 0 {
		wanted = s.motion.programme
		if wanted == nil && s.motion.live != nil {
			wanted = s.motion.live(s.now())
		}
		if wanted != nil && len(wanted.steps) > d.capacity {
			wanted = nil
		}
	}
	target := s.frame.pixels
	if wanted != nil {
		target = wanted.first.pixels
	}
	messages := update(d.shown, target, d.unknown)
	d.shown, d.unknown = target, nil
	if wanted != nil {
		messages = append(messages, wanted.messages()...)
		d.playing, d.playingID = wanted, s.motion.id
	}
	if len(messages) == 0 {
		return
	}
	if d.acks {
		messages[len(messages)-1][0] |= lastFlag
	}
	d.busy, d.busySince = true, s.now()
	select {
	case d.out <- messages:
		d.sent++
	default:
		// The last picture has not even left yet: the connection is stuck.
		// Nothing may wait for it here, or one dead display would hold up
		// everything. What it shows is unknown from now on; try again
		// when the patience with it runs out.
		d.shown, d.unknown, d.playing, d.playingID, d.stale = nil, nil, nil, 0, true
	}
}

// Described is what someone gets who asks what the display shows.
type Described struct {
	Showing   string         `json:"showing"`
	Card      map[string]any `json:"card,omitempty"`
	Since     string         `json:"since"`
	Connected int            `json:"displays_connected"`
	Displays  []DisplayCount `json:"displays"`
}

type DisplayCount struct {
	Sent    int `json:"pictures_sent"`
	Skipped int `json:"pictures_skipped"`
	// The display is playing an animation by itself.
	Playing bool `json:"playing_by_itself"`
}

func (s *Screen) Describe() Described {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Described{Showing: "clock", Since: s.shownAt.UTC().Format(time.RFC3339), Connected: len(s.displays), Displays: []DisplayCount{}}
	if c := s.card; c != nil {
		out.Showing = c.Kind
		// The card as it was sent, without the bulky parts.
		card := map[string]any{"kind": c.Kind}
		add := func(name string, value any, set bool) {
			if set {
				card[name] = value
			}
		}
		add("state", c.State, c.State != "")
		add("title", c.Title, c.Title != "")
		add("detail", c.Detail, c.Detail != "")
		add("value", c.Value, c.Value != nil)
		add("label", c.Label, c.Label != "")
		add("unit", c.Unit, c.Unit != "")
		add("percent", c.Percent, c.Kind == "progress")
		add("text", c.Text, c.Text != "")
		add("seconds", c.Seconds, c.Seconds != 0)
		add("frames", len(c.Frames), len(c.Frames) > 0)
		add("fps", c.FPS, c.FPS != 0)
		out.Card = card
	}
	for d := range s.displays {
		out.Displays = append(out.Displays, DisplayCount{d.sent, d.skipped, d.playing != nil})
	}
	return out
}

// Picture gives the current picture as a PNG.
func (s *Screen) Picture() []byte {
	s.mu.Lock()
	frame := s.frame
	s.mu.Unlock()
	return frame.PNG()
}
