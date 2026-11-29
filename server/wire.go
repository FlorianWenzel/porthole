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

import (
	"errors"
	"image"
)

const (
	maxMessage = 1000
	header     = 5
	modeRaw    = 1
	modeRuns   = 2
	lastFlag   = 0x80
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
// unknown, send everything) into one showing `wanted`.
func update(shown, wanted []uint16) [][]byte {
	var messages [][]byte
	differs := func(row int) bool {
		if shown == nil {
			return true
		}
		for i := row * Side; i < (row+1)*Side; i++ {
			if shown[i] != wanted[i] {
				return true
			}
		}
		return false
	}
	for y := 0; y < Side; {
		if !differs(y) {
			y++
			continue
		}
		// The next band of rows that differ...
		end := y
		for end+1 < Side && differs(end+1) {
			end++
		}
		// ...and the columns within which they do.
		x0, x1 := 0, Side-1
		if shown != nil {
			column := func(x int) bool {
				for row := y; row <= end; row++ {
					if shown[row*Side+x] != wanted[row*Side+x] {
						return true
					}
				}
				return false
			}
			for !column(x0) {
				x0++
			}
			for !column(x1) {
				x1--
			}
		}
		// Cut the band into messages of as many rows as fit.
		rawRow := (x1 - x0 + 1) * 2
		from := y
		var runs []byte
		for row := y; row <= end; row++ {
			before := len(runs)
			runs = rowRuns(wanted, row, x0, x1, runs)
			size := min(len(runs), (row-from+1)*rawRow)
			if row > from && header+size > maxMessage {
				messages = append(messages, piece(wanted, x0, x1, from, row-1, runs[:before]))
				runs = append([]byte{}, runs[before:]...)
				from = row
			}
		}
		messages = append(messages, piece(wanted, x0, x1, from, end, runs))
		y = end + 1
	}
	return messages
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
