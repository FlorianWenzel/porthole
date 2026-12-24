package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// Writes the QR code for PORTHOLE_QR_TEXT, black on white, to the PNG named
// in PORTHOLE_QR_PNG: for checking it with a reader. Skipped otherwise.
func TestQRFile(t *testing.T) {
	text, out := os.Getenv("PORTHOLE_QR_TEXT"), os.Getenv("PORTHOLE_QR_PNG")
	if text == "" || out == "" {
		t.Skip("no text named")
	}
	code, err := QRCode(text)
	if err != nil {
		t.Fatal(err)
	}
	const scale, quiet = 8, 4
	side := (len(code) + 2*quiet) * scale
	picture := image.NewGray(image.Rect(0, 0, side, side))
	for i := range picture.Pix {
		picture.Pix[i] = 255
	}
	for y, row := range code {
		for x, dark := range row {
			if dark {
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						picture.SetGray((x+quiet)*scale+dx, (y+quiet)*scale+dy, color.Gray{})
					}
				}
			}
		}
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	_ = png.Encode(file, picture)
}
