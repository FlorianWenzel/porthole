package main

// What goes down the wire to the display. The display keeps no picture in
// memory; it paints each message straight onto the glass. So a change is
// sent as the rectangles that differ from what the display already shows.
//
// One message (binary, at most maxMessage bytes):
//   byte 0      1 = pixels follow one by one, 2 = pixels follow as runs;
//               plus 128 on the last message of a picture, if the display
//               is one that answers "ok" when it has painted it
//   bytes 1..4  x, y, width, height of the rectangle
//   then        mode 1: two bytes per pixel (RGB565, high byte first)
//               mode 2: runs of [count 1..255][high byte][low byte]
// Pixels fill the rectangle row by row. A run never crosses a row.
//
// A display with memory to spare can also be given a short animation to
// play by itself, which makes it as smooth as the display can paint and
// independent of the network:
//   byte 0 = 3  a programme follows: number of steps (2 bytes), time per
//               step in milliseconds (2), 1 if it starts again after the
//               last step else 0 (1), its length in bytes (4)
//   byte 0 = 4  the next bytes of the programme
//   byte 0 = 5  play it (always the last message of its "picture")
// A programme is its steps one after the other. A step is the number of its
// pieces (2 bytes), then each piece's length (2 bytes) and the piece: a
// message of mode 1 or 2 as above. Numbers have their high byte first.

import (
	"errors"
	"image"
	"time"
)

const (
	maxMessage    = 1000
	header        = 5
	modeRaw       = 1
	modeRuns      = 2
	modeProgramme = 3
	modeData      = 4
	modePlay      = 5
	lastFlag      = 0x80
)

// The pixels outside the round window are never seen; they are made black
// so that they cost nothing to send.
var inside = func() []bool {
	mask := make([]bool, Side*Side)
	for y := 0; y < Side; y++ {
		for x := 0; x < Side; x++ {
			dx, dy := float64(x)-119.5, float64(y)-119.5
			mask[y*Side+x] = dx*dx+dy*dy <= 120.5*120.5
		}
	}
	return mask
}()

// toPixels turns a picture into what the display takes: RGB565, row by row.
func toPixels(picture *image.RGBA) []uint16 {
	pixels := make([]uint16, Side*Side)
	for i := range pixels {
		if !inside[i] {
			continue
		}
		p := picture.Pix[i*4 : i*4+3]
		pixels[i] = uint16(p[0]&0xf8)<<8 | uint16(p[1]&0xfc)<<3 | uint16(p[2])>>3
	}
	return pixels
}

func rowRuns(pixels []uint16, y, x0, x1 int, runs []byte) []byte {
	colour := pixels[y*Side+x0]
	count := 1
	for x := x0 + 1; x <= x1; x++ {
		next := pixels[y*Side+x]
		if next == colour && count < 255 {
			count++
			continue
		}
		runs = append(runs, byte(count), byte(colour>>8), byte(colour))
		colour, count = next, 1
	}
	return append(runs, byte(count), byte(colour>>8), byte(colour))
}

func piece(pixels []uint16, x0, x1, yFrom, yTo int, runs []byte) []byte {
	width, height := x1-x0+1, yTo-yFrom+1
	raw := width * height * 2
	if len(runs) <= raw {
		return append([]byte{modeRuns, byte(x0), byte(yFrom), byte(width), byte(height)}, runs...)
	}
	message := make([]byte, 0, header+raw)
	message = append(message, modeRaw, byte(x0), byte(yFrom), byte(width), byte(height))
	for y := yFrom; y <= yTo; y++ {
		for x := x0; x <= x1; x++ {
			p := pixels[y*Side+x]
			message = append(message, byte(p>>8), byte(p))
		}
	}
	return message
}

// update gives the messages that turn a display showing `shown` (nil:
// unknown, send everything) into one showing `wanted`. Where `unknown` is
// set, what the display shows is not known either.
//
// What differs is cut into rectangles with nothing unchanged running
// through them: several small things that move, far apart, cost only
// themselves and not what lies between them.
func update(shown, wanted []uint16, unknown []bool) [][]byte {
	var messages [][]byte
	differs := func(x, y int) bool {
		i := y*Side + x
		return shown == nil || shown[i] != wanted[i] || (unknown != nil && unknown[i])
	}
	rowDiffers := func(y, x0, x1 int) bool {
		for x := x0; x <= x1; x++ {
			if differs(x, y) {
				return true
			}
		}
		return false
	}
	columnDiffers := func(x, y0, y1 int) bool {
		for y := y0; y <= y1; y++ {
			if differs(x, y) {
				return true
			}
		}
		return false
	}
	// emit sends one rectangle, in messages of as many rows as fit.
	emit := func(x0, y0, x1, y1 int) {
		rawRow := (x1 - x0 + 1) * 2
		from := y0
		var runs []byte
		for row := y0; row <= y1; row++ {
			before := len(runs)
			runs = rowRuns(wanted, row, x0, x1, runs)
			size := min(len(runs), (row-from+1)*rawRow)
			if row > from && header+size > maxMessage {
				messages = append(messages, piece(wanted, x0, x1, from, row-1, runs[:before]))
				runs = append([]byte{}, runs[before:]...)
				from = row
			}
		}
		messages = append(messages, piece(wanted, x0, x1, from, y1, runs))
	}
	// A gap of unchanged rows or columns this wide is worth a cut: less
	// costs more in new headers than it saves.
	const gap = 3
	var cut func(x0, y0, x1, y1 int)
	cut = func(x0, y0, x1, y1 int) {
		// Shrink to what differs.
		for y0 <= y1 && !rowDiffers(y0, x0, x1) {
			y0++
		}
		for y1 >= y0 && !rowDiffers(y1, x0, x1) {
			y1--
		}
		if y0 > y1 {
			return
		}
		for !columnDiffers(x0, y0, y1) {
			x0++
		}
		for !columnDiffers(x1, y0, y1) {
			x1--
		}
		// Cut along the first run of unchanged rows, or else columns.
		for y := y0; y <= y1; y++ {
			end := y
			for end <= y1 && !rowDiffers(end, x0, x1) {
				end++
			}
			if end-y >= gap {
				cut(x0, y0, x1, y-1)
				cut(x0, end, x1, y1)
				return
			}
			y = max(y, end-1)
		}
		for x := x0; x <= x1; x++ {
			end := x
			for end <= x1 && !columnDiffers(end, y0, y1) {
				end++
			}
			if end-x >= gap {
				cut(x0, y0, x-1, y1)
				cut(end, y0, x1, y1)
				return
			}
			x = max(x, end-1)
		}
		emit(x0, y0, x1, y1)
	}
	if shown == nil {
		emit(0, 0, Side-1, Side-1)
	} else {
		cut(0, 0, Side-1, Side-1)
	}
	return messages
}

// A programme is an animation a display plays by itself.
type programme struct {
	first   *Frame        // what the display must show before it starts
	steps   []byte        // as described above
	count   int           // of steps
	every   time.Duration // per step
	again   bool          // start again after the last step
	touched []bool        // the pixels any step changes
}

// newProgramme makes the programme that shows these pictures one after the
// other; nil if there is nothing in them that moves.
func newProgramme(frames []*Frame, every time.Duration, again bool) *programme {
	p := &programme{first: frames[0], every: every, again: again, touched: make([]bool, Side*Side)}
	last := len(frames) - 1
	if again {
		last = len(frames) // and from the last picture back to the first
	}
	for k := 0; k < last; k++ {
		from, to := frames[k].pixels, frames[(k+1)%len(frames)].pixels
		pieces := update(from, to, nil)
		p.steps = append(p.steps, byte(len(pieces)>>8), byte(len(pieces)))
		for _, piece := range pieces {
			p.steps = append(p.steps, byte(len(piece)>>8), byte(len(piece)))
			p.steps = append(p.steps, piece...)
		}
		for i := range from {
			if from[i] != to[i] {
				p.touched[i] = true
			}
		}
		p.count++
	}
	millis := every.Milliseconds()
	if p.count == 0 || p.count > 0xffff || millis < 1 || millis > 0xffff {
		return nil
	}
	return p
}

// messages gives what sends a programme to a display and starts it.
func (p *programme) messages() [][]byte {
	millis, size := p.every.Milliseconds(), len(p.steps)
	again := byte(0)
	if p.again {
		again = 1
	}
	out := [][]byte{{modeProgramme, byte(p.count >> 8), byte(p.count), byte(millis >> 8), byte(millis), again,
		byte(size >> 24), byte(size >> 16), byte(size >> 8), byte(size)}}
	for at := 0; at < size; at += maxMessage - 1 {
		out = append(out, append([]byte{modeData}, p.steps[at:min(at+maxMessage-1, size)]...))
	}
	return append(out, []byte{modePlay})
}

// paintMessage does what a display does with a message. Used by the tests.
func paintMessage(glass []uint16, message []byte) error {
	if len(message) < header {
		return errors.New("message too short")
	}
	mode := message[0] &^ lastFlag
	x0, y0, width, height := int(message[1]), int(message[2]), int(message[3]), int(message[4])
	if (mode != modeRaw && mode != modeRuns) || width == 0 || height == 0 || x0+width > Side || y0+height > Side {
		return errors.New("message makes no sense")
	}
	at, left := header, 0
	var colour uint16
	for y := y0; y < y0+height; y++ {
		for x := x0; x < x0+width; x++ {
			if mode == modeRaw {
				if at+2 > len(message) {
					return errors.New("message cut short")
				}
				colour = uint16(message[at])<<8 | uint16(message[at+1])
				at += 2
			} else {
				if left == 0 {
					if at+3 > len(message) || message[at] == 0 {
						return errors.New("message cut short")
					}
					left = int(message[at])
					colour = uint16(message[at+1])<<8 | uint16(message[at+2])
					at += 3
				}
				left--
			}
			glass[y*Side+x] = colour
		}
	}
	if at != len(message) || left != 0 {
		return errors.New("message does not fill its rectangle exactly")
	}
	return nil
}
