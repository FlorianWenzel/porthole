package main

// Text: the fonts built into the server and how <text> is laid out.

import (
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The Go fonts come with the Go tooling; nothing has to be installed.
var fonts = map[string]*sfnt.Font{}

func init() {
	for name, data := range map[string][]byte{
		"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF, "bolditalic": gobolditalic.TTF,
		"mono": gomono.TTF, "monobold": gomonobold.TTF,
	} {
		parsed, err := sfnt.Parse(data)
		if err != nil {
			panic(err)
		}
		fonts[name] = parsed
	}
}

func fontFor(s style) *sfnt.Font {
	switch {
	case s.mono && s.bold:
		return fonts["monobold"]
	case s.mono:
		return fonts["mono"]
	case s.bold && s.italic:
		return fonts["bolditalic"]
	case s.bold:
		return fonts["bold"]
	case s.italic:
		return fonts["italic"]
	}
	return fonts["regular"]
}

// sfnt wants a buffer that is not shared between goroutines.
var buffers = sync.Pool{New: func() any { return &sfnt.Buffer{} }}

// TextWidth is how wide a line of text is at a font size.
func TextWidth(text string, size float64, bold bool) float64 {
	return textWidth(text, style{fontSize: size, bold: bold})
}

func textWidth(text string, s style) float64 {
	face, buffer := fontFor(s), buffers.Get().(*sfnt.Buffer)
	defer buffers.Put(buffer)
	ppem := fixed.Int26_6(s.fontSize * 64)
	width := fixed.Int26_6(0)
	for _, r := range text {
		index, err := face.GlyphIndex(buffer, r)
		if err != nil {
			continue
		}
		if advance, err := face.GlyphAdvance(buffer, index, ppem, font.HintingNone); err == nil {
			width += advance
		}
	}
	return float64(width) / 64
}

// A run is a piece of text in one style; a chunk is the runs that are
// placed, and anchored, together.
type run struct {
	text  string
	style style
}

type chunk struct {
	x, y float64
	runs []run
}

func (r *renderer) text(n *node, ctm matrix, s style) {
	xs, ys := numbers(n.attrs["x"]), numbers(n.attrs["y"])
	first := chunk{}
	if len(xs) > 0 {
		first.x = xs[0]
	}
	if len(ys) > 0 {
		first.y = ys[0]
	}
	first.x += length(n.attrs["dx"], r.width, 0)
	first.y += length(n.attrs["dy"], s.fontSize, 0)
	chunks := []chunk{first}
	var collect func(parent *node, s style, depth int)
	collect = func(parent *node, s style, depth int) {
		for _, child := range parent.children {
			if child.isText {
				// White space is one space, however much of it is written.
				words := strings.Join(strings.Fields(child.text), " ")
				if words == "" {
					continue
				}
				current := &chunks[len(chunks)-1]
				if len(child.text) > 0 && strings.TrimLeft(child.text, " \t\r\n") != child.text && len(current.runs) > 0 {
					words = " " + words
				}
				if strings.TrimRight(child.text, " \t\r\n") != child.text {
					words += " "
				}
				current.runs = append(current.runs, run{words, s})
				continue
			}
			if child.name != "tspan" || depth > 8 {
				continue
			}
			inner := r.styled(child, s)
			_, hasX := child.attrs["x"]
			_, hasY := child.attrs["y"]
			_, hasDy := child.attrs["dy"]
			if hasX || hasY || hasDy {
				// A tspan that says where it goes starts a line of its own.
				last := chunks[len(chunks)-1]
				next := chunk{x: last.x, y: last.y}
				if hasX {
					next.x = length(child.attrs["x"], r.width, next.x)
				}
				if hasY {
					next.y = length(child.attrs["y"], r.height, next.y)
				}
				dy := child.attrs["dy"]
				if strings.HasSuffix(dy, "em") {
					next.y += length(dy, 1, 0) * inner.fontSize
				} else {
					next.y += length(dy, inner.fontSize, 0)
				}
				chunks = append(chunks, next)
			}
			collect(child, inner, depth+1)
		}
	}
	collect(n, s, 0)

	buffer := buffers.Get().(*sfnt.Buffer)
	defer buffers.Put(buffer)
	for _, c := range chunks {
		if len(c.runs) == 0 {
			continue
		}
		// Spaces at the very ends of a line do not count.
		c.runs[0].text = strings.TrimLeft(c.runs[0].text, " ")
		c.runs[len(c.runs)-1].text = strings.TrimRight(c.runs[len(c.runs)-1].text, " ")
		total := 0.0
		for _, piece := range c.runs {
			total += textWidth(piece.text, piece.style)
		}
		pen := c.x
		switch s.anchor {
		case "middle":
			pen -= total / 2
		case "end":
			pen -= total
		}
		for _, piece := range c.runs {
			face := fontFor(piece.style)
			size := piece.style.fontSize
			if size <= 0 {
				continue
			}
			ppem := fixed.Int26_6(size * 64)
			baseline := c.y
			switch piece.style.baseline {
			case "middle", "central":
				baseline += size * 0.36
			case "hanging", "text-before-edge", "text-top":
				baseline += size * 0.74
			}
			form := &shape{ctm: ctm}
			for _, char := range piece.text {
				index, err := face.GlyphIndex(buffer, char)
				if err != nil {
					continue
				}
				segments, err := face.LoadGlyph(buffer, index, ppem, nil)
				if err == nil {
					at := func(p fixed.Point26_6) point {
						return point{pen + float64(p.X)/64, baseline + float64(p.Y)/64}
					}
					for _, segment := range segments {
						switch segment.Op {
						case sfnt.SegmentOpMoveTo:
							form.moveTo(at(segment.Args[0]))
						case sfnt.SegmentOpLineTo:
							form.lineTo(at(segment.Args[0]))
						case sfnt.SegmentOpQuadTo:
							form.quadTo(at(segment.Args[0]), at(segment.Args[1]))
						case sfnt.SegmentOpCubeTo:
							form.cubicTo(at(segment.Args[0]), at(segment.Args[1]), at(segment.Args[2]))
						}
					}
				}
				if advance, err := face.GlyphAdvance(buffer, index, ppem, font.HintingNone); err == nil {
					pen += float64(advance) / 64
				}
			}
			for i := range form.outlines {
				form.outlines[i].closed = true
			}
			r.paintShape(form.outlines, ctm, piece.style, true)
		}
	}
}
