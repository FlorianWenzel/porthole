package main

// A small SVG renderer: enough of SVG to draw what a 240 x 240 display can
// show, and nothing that needs a dependency. Shapes, paths, strokes, text,
// gradients, transforms, opacity and embedded pictures are understood;
// style sheets, filters, masks, clip paths, patterns, <use> and animation
// are not, and are skipped without complaint.

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/vector"
)

// Side is the display's width and height in pixels.
const Side = 240

const (
	maxNodes = 20000
	maxDepth = 48
)

type node struct {
	name     string
	attrs    map[string]string
	children []*node
	text     string // text directly inside, for <text> and <tspan>; children hold the order
	isText   bool   // a run of characters between elements
}

func parseSVG(source string) (*node, map[string]*node, error) {
	decoder := xml.NewDecoder(strings.NewReader(source))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	var root *node
	var stack []*node
	ids := map[string]*node{}
	count := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, nil, fmt.Errorf("not well-formed: %v", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			count++
			if count > maxNodes || len(stack) > maxDepth {
				return nil, nil, errors.New("the picture is too complicated")
			}
			n := &node{name: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			// style="fill:red; stroke:blue" counts like attributes, and wins.
			for _, declaration := range strings.Split(n.attrs["style"], ";") {
				if name, value, ok := strings.Cut(declaration, ":"); ok {
					n.attrs[strings.TrimSpace(name)] = strings.TrimSpace(value)
				}
			}
			if id := n.attrs["id"]; id != "" {
				ids[id] = n
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				if parent.name == "text" || parent.name == "tspan" {
					parent.children = append(parent.children, &node{isText: true, text: string(t)})
				}
			}
		}
	}
	if root == nil || root.name != "svg" {
		return nil, nil, errors.New("svg must be an SVG document")
	}
	return root, ids, nil
}

// ---------------------------------------------------------------- geometry

type point struct{ x, y float64 }

// matrix maps (x, y) to (a*x + c*y + e, b*x + d*y + f).
type matrix struct{ a, b, c, d, e, f float64 }

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) apply(p point) point {
	return point{m.a*p.x + m.c*p.y + m.e, m.b*p.x + m.d*p.y + m.f}
}

// then gives the matrix that applies `inner` first and m afterwards.
func (m matrix) then(inner matrix) matrix {
	return matrix{
		m.a*inner.a + m.c*inner.b, m.b*inner.a + m.d*inner.b,
		m.a*inner.c + m.c*inner.d, m.b*inner.c + m.d*inner.d,
		m.a*inner.e + m.c*inner.f + m.e, m.b*inner.e + m.d*inner.f + m.f,
	}
}

func (m matrix) scale() float64 { return math.Sqrt(math.Abs(m.a*m.d - m.b*m.c)) }

func (m matrix) inverse() (matrix, bool) {
	det := m.a*m.d - m.b*m.c
	if math.Abs(det) < 1e-12 {
		return identity, false
	}
	return matrix{
		m.d / det, -m.b / det, -m.c / det, m.a / det,
		(m.c*m.f - m.d*m.e) / det, (m.b*m.e - m.a*m.f) / det,
	}, true
}

// numbers reads the numbers out of a list such as "1,2 3-4.5e1".
func numbers(text string) []float64 {
	var out []float64
	i := 0
	for i < len(text) {
		c := text[i]
		if !(c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9')) {
			i++
			continue
		}
		start := i
		i++
		dot := c == '.'
		for i < len(text) {
			c = text[i]
			if c >= '0' && c <= '9' {
				i++
			} else if c == '.' && !dot {
				dot = true
				i++
			} else if (c == 'e' || c == 'E') && i+1 < len(text) && (text[i+1] == '-' || text[i+1] == '+' || (text[i+1] >= '0' && text[i+1] <= '9')) {
				i += 2
			} else {
				break
			}
		}
		if value, err := strconv.ParseFloat(text[start:i], 64); err == nil {
			out = append(out, value)
		}
	}
	return out
}

func parseTransform(text string) matrix {
	m := identity
	for text != "" {
		open := strings.IndexByte(text, '(')
		shut := strings.IndexByte(text, ')')
		if open < 0 || shut < open {
			break
		}
		name := strings.Trim(text[:open], " ,\t\n")
		n := numbers(text[open+1 : shut])
		text = text[shut+1:]
		get := func(i int, fallback float64) float64 {
			if i < len(n) {
				return n[i]
			}
			return fallback
		}
		var step matrix
		switch name {
		case "matrix":
			if len(n) != 6 {
				continue
			}
			step = matrix{n[0], n[1], n[2], n[3], n[4], n[5]}
		case "translate":
			step = matrix{1, 0, 0, 1, get(0, 0), get(1, 0)}
		case "scale":
			step = matrix{get(0, 1), 0, 0, get(1, get(0, 1)), 0, 0}
		case "rotate":
			sin, cos := math.Sincos(get(0, 0) * math.Pi / 180)
			cx, cy := get(1, 0), get(2, 0)
			step = matrix{1, 0, 0, 1, cx, cy}.then(matrix{cos, sin, -sin, cos, 0, 0}).then(matrix{1, 0, 0, 1, -cx, -cy})
		case "skewX":
			step = matrix{1, 0, math.Tan(get(0, 0) * math.Pi / 180), 1, 0, 0}
		case "skewY":
			step = matrix{1, math.Tan(get(0, 0) * math.Pi / 180), 0, 1, 0, 0}
		default:
			continue
		}
		m = m.then(step)
	}
	return m
}

// A shape is a list of outlines in device pixels, curves already flattened.
type outline struct {
	points []point
	closed bool
}

type shape struct {
	outlines []outline
	ctm      matrix
	start    point // of the current outline, in user space
	at       point // the pen, in user space
}

func (s *shape) moveTo(p point) {
	s.outlines = append(s.outlines, outline{points: []point{s.ctm.apply(p)}})
	s.start, s.at = p, p
}

func (s *shape) lineTo(p point) {
	if len(s.outlines) == 0 {
		s.moveTo(s.at)
	}
	last := &s.outlines[len(s.outlines)-1]
	if last.closed { // drawing on after a "Z" starts where the outline started
		s.moveTo(s.start)
		last = &s.outlines[len(s.outlines)-1]
	}
	last.points = append(last.points, s.ctm.apply(p))
	s.at = p
}

func (s *shape) close() {
	if len(s.outlines) > 0 {
		s.outlines[len(s.outlines)-1].closed = true
		s.at = s.start
	}
}

// steps says into how many lines to cut a curve of roughly this length.
func (s *shape) steps(length float64) int {
	n := int(math.Ceil(length * s.ctm.scale() / 2.5))
	return max(4, min(n, 80))
}

func (s *shape) cubicTo(c1, c2, p point) {
	from := s.at
	length := dist(from, c1) + dist(c1, c2) + dist(c2, p)
	n := s.steps(length)
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		s.lineTo(point{
			u*u*u*from.x + 3*u*u*t*c1.x + 3*u*t*t*c2.x + t*t*t*p.x,
			u*u*u*from.y + 3*u*u*t*c1.y + 3*u*t*t*c2.y + t*t*t*p.y,
		})
	}
}

func (s *shape) quadTo(c, p point) {
	from := s.at
	s.cubicTo(
		point{from.x + 2.0/3*(c.x-from.x), from.y + 2.0/3*(c.y-from.y)},
		point{p.x + 2.0/3*(c.x-p.x), p.y + 2.0/3*(c.y-p.y)},
		p,
	)
}

// arcTo is the SVG path arc: an ellipse piece from the pen to p.
func (s *shape) arcTo(rx, ry, rotation float64, large, sweep bool, p point) {
	from := s.at
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || (from == p) {
		s.lineTo(p)
		return
	}
	sin, cos := math.Sincos(rotation * math.Pi / 180)
	dx, dy := (from.x-p.x)/2, (from.y-p.y)/2
	x1, y1 := cos*dx+sin*dy, -sin*dx+cos*dy
	if grow := x1*x1/(rx*rx) + y1*y1/(ry*ry); grow > 1 {
		rx *= math.Sqrt(grow)
		ry *= math.Sqrt(grow)
	}
	numerator := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	factor := math.Sqrt(math.Max(0, numerator) / (rx*rx*y1*y1 + ry*ry*x1*x1))
	if large == sweep {
		factor = -factor
	}
	cxp, cyp := factor*rx*y1/ry, -factor*ry*x1/rx
	cx, cy := cos*cxp-sin*cyp+(from.x+p.x)/2, sin*cxp+cos*cyp+(from.y+p.y)/2
	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	start := angle(1, 0, (x1-cxp)/rx, (y1-cyp)/ry)
	turn := angle((x1-cxp)/rx, (y1-cyp)/ry, (-x1-cxp)/rx, (-y1-cyp)/ry)
	if !sweep && turn > 0 {
		turn -= 2 * math.Pi
	} else if sweep && turn < 0 {
		turn += 2 * math.Pi
	}
	n := s.steps(math.Abs(turn) * math.Max(rx, ry))
	for i := 1; i <= n; i++ {
		if i == n {
			s.lineTo(p)
			break
		}
		a := start + turn*float64(i)/float64(n)
		ex, ey := rx*math.Cos(a), ry*math.Sin(a)
		s.lineTo(point{cos*ex - sin*ey + cx, sin*ex + cos*ey + cy})
	}
}

func (s *shape) ellipse(cx, cy, rx, ry float64) {
	if rx <= 0 || ry <= 0 {
		return
	}
	n := max(16, s.steps(2*math.Pi*math.Max(rx, ry)))
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		p := point{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
		if i == 0 {
			s.moveTo(p)
		} else {
			s.lineTo(p)
		}
	}
	s.close()
}

func (s *shape) rect(x, y, w, h, rx, ry float64) {
	if w <= 0 || h <= 0 {
		return
	}
	rx, ry = math.Min(rx, w/2), math.Min(ry, h/2)
	if rx <= 0 || ry <= 0 {
		s.moveTo(point{x, y})
		s.lineTo(point{x + w, y})
		s.lineTo(point{x + w, y + h})
		s.lineTo(point{x, y + h})
		s.close()
		return
	}
	s.moveTo(point{x + rx, y})
	s.lineTo(point{x + w - rx, y})
	s.arcTo(rx, ry, 0, false, true, point{x + w, y + ry})
	s.lineTo(point{x + w, y + h - ry})
	s.arcTo(rx, ry, 0, false, true, point{x + w - rx, y + h})
	s.lineTo(point{x + rx, y + h})
	s.arcTo(rx, ry, 0, false, true, point{x, y + h - ry})
	s.lineTo(point{x, y + ry})
	s.arcTo(rx, ry, 0, false, true, point{x + rx, y})
	s.close()
}

// path reads the "d" of a <path>.
func (s *shape) path(d string) {
	i := 0
	var command byte
	var lastControl point
	var lastKind byte
	// number reads the next number; ok is false when there is none before
	// the next command letter.
	number := func() (float64, bool) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
		if i >= len(d) {
			return 0, false
		}
		c := d[i]
		if !(c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9')) {
			return 0, false
		}
		start := i
		i++
		dot := c == '.'
		for i < len(d) {
			c = d[i]
			if c >= '0' && c <= '9' {
				i++
			} else if c == '.' && !dot {
				dot = true
				i++
			} else if (c == 'e' || c == 'E') && i+1 < len(d) && (d[i+1] == '-' || d[i+1] == '+' || (d[i+1] >= '0' && d[i+1] <= '9')) {
				i += 2
			} else {
				break
			}
		}
		value, err := strconv.ParseFloat(d[start:i], 64)
		return value, err == nil
	}
	// flag reads one of the single-digit flags of an arc, which may be
	// written without anything between them.
	flag := func() (bool, bool) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return d[i-1] == '1', true
		}
		return false, false
	}
	for guard := 0; guard < 100000; guard++ {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
		if i >= len(d) {
			return
		}
		if c := d[i]; (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			command = c
			i++
		} else if command == 0 {
			return
		} else if command == 'M' { // more pairs after a move are lines
			command = 'L'
		} else if command == 'm' {
			command = 'l'
		}
		relative := command >= 'a'
		origin := point{}
		if relative {
			origin = s.at
		}
		read := func(count int) ([]float64, bool) {
			values := make([]float64, count)
			for k := range values {
				value, ok := number()
				if !ok {
					return nil, false
				}
				values[k] = value
			}
			return values, true
		}
		kind := command | 0x20
		switch kind {
		case 'z':
			s.close()
		case 'm', 'l', 't':
			v, ok := read(2)
			if !ok {
				return
			}
			p := point{origin.x + v[0], origin.y + v[1]}
			switch kind {
			case 'm':
				s.moveTo(p)
			case 'l':
				s.lineTo(p)
			default:
				control := s.at
				if lastKind == 'q' || lastKind == 't' {
					control = point{2*s.at.x - lastControl.x, 2*s.at.y - lastControl.y}
				}
				s.quadTo(control, p)
				lastControl = control
			}
		case 'h':
			v, ok := read(1)
			if !ok {
				return
			}
			s.lineTo(point{origin.x + v[0], s.at.y})
		case 'v':
			v, ok := read(1)
			if !ok {
				return
			}
			s.lineTo(point{s.at.x, origin.y + v[0]})
		case 'c':
			v, ok := read(6)
			if !ok {
				return
			}
			lastControl = point{origin.x + v[2], origin.y + v[3]}
			s.cubicTo(point{origin.x + v[0], origin.y + v[1]}, lastControl, point{origin.x + v[4], origin.y + v[5]})
		case 's':
			v, ok := read(4)
			if !ok {
				return
			}
			first := s.at
			if lastKind == 'c' || lastKind == 's' {
				first = point{2*s.at.x - lastControl.x, 2*s.at.y - lastControl.y}
			}
			lastControl = point{origin.x + v[0], origin.y + v[1]}
			s.cubicTo(first, lastControl, point{origin.x + v[2], origin.y + v[3]})
		case 'q':
			v, ok := read(4)
			if !ok {
				return
			}
			lastControl = point{origin.x + v[0], origin.y + v[1]}
			s.quadTo(lastControl, point{origin.x + v[2], origin.y + v[3]})
		case 'a':
			v, ok := read(3)
			if !ok {
				return
			}
			large, ok1 := flag()
			sweep, ok2 := flag()
			end, ok3 := read(2)
			if !ok1 || !ok2 || !ok3 {
				return
			}
			s.arcTo(v[0], v[1], v[2], large, sweep, point{origin.x + end[0], origin.y + end[1]})
		default:
			return
		}
		lastKind = kind
	}
}

func dist(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

// stroked gives the outlines that, filled, are the stroke of a shape: one
// piece per line, joint and end. They overlap; all run the same way round,
// so filling them together gives their union.
func stroked(in []outline, width float64, linecap, linejoin string, miterLimit float64) []outline {
	half := width / 2
	var out []outline
	add := func(points ...point) {
		area := 0.0
		for i, p := range points {
			q := points[(i+1)%len(points)]
			area += p.x*q.y - q.x*p.y
		}
		if area == 0 {
			return
		}
		if area < 0 {
			for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
				points[i], points[j] = points[j], points[i]
			}
		}
		out = append(out, outline{points: points, closed: true})
	}
	disc := func(c point) {
		n := max(8, min(int(half*2.5)+6, 40))
		points := make([]point, n)
		for i := range points {
			a := 2 * math.Pi * float64(i) / float64(n)
			points[i] = point{c.x + half*math.Cos(a), c.y + half*math.Sin(a)}
		}
		add(points...)
	}
	for _, line := range in {
		// Points that sit on top of each other give no direction.
		var pts []point
		for _, p := range line.points {
			if len(pts) == 0 || dist(pts[len(pts)-1], p) > 1e-6 {
				pts = append(pts, p)
			}
		}
		closed := line.closed
		if closed && len(pts) > 1 && dist(pts[0], pts[len(pts)-1]) < 1e-6 {
			pts = pts[:len(pts)-1]
		}
		if len(pts) == 1 {
			// A line of no length is a dot, if its ends are round or square.
			if linecap == "round" {
				disc(pts[0])
			} else if linecap == "square" {
				p := pts[0]
				add(point{p.x - half, p.y - half}, point{p.x + half, p.y - half}, point{p.x + half, p.y + half}, point{p.x - half, p.y + half})
			}
			continue
		}
		if len(pts) < 2 {
			continue
		}
		segments := len(pts) - 1
		if closed {
			segments = len(pts)
		}
		normal := func(i int) point {
			a, b := pts[i%len(pts)], pts[(i+1)%len(pts)]
			length := dist(a, b)
			return point{-(b.y - a.y) / length * half, (b.x - a.x) / length * half}
		}
		for i := 0; i < segments; i++ {
			a, b := pts[i], pts[(i+1)%len(pts)]
			n := normal(i)
			if !closed && linecap == "square" {
				along := point{n.y, -n.x}
				if i == 0 {
					a = point{a.x - along.x, a.y - along.y}
				}
				if i == segments-1 {
					b = point{b.x + along.x, b.y + along.y}
				}
			}
			add(point{a.x + n.x, a.y + n.y}, point{b.x + n.x, b.y + n.y}, point{b.x - n.x, b.y - n.y}, point{a.x - n.x, a.y - n.y})
		}
		// Joints.
		first, last := 1, segments-1
		if closed {
			first, last = 0, segments-1
		}
		for i := first; i <= last; i++ {
			v := pts[i%len(pts)]
			n1 := normal((i - 1 + len(pts)) % len(pts))
			n2 := normal(i)
			if linejoin == "round" {
				disc(v)
				continue
			}
			for _, side := range []float64{1, -1} {
				a := point{v.x + side*n1.x, v.y + side*n1.y}
				b := point{v.x + side*n2.x, v.y + side*n2.y}
				sum := point{n1.x + n2.x, n1.y + n2.y}
				length := math.Hypot(sum.x, sum.y)
				// cos of half the angle between the two normals
				cosHalf := length / (2 * half)
				if linejoin != "bevel" && cosHalf > 1e-6 && 1/cosHalf <= miterLimit {
					reach := half / cosHalf
					tip := point{v.x + side*sum.x/length*reach, v.y + side*sum.y/length*reach}
					add(v, a, tip, b)
				} else {
					add(v, a, b)
				}
			}
		}
		if !closed && linecap == "round" {
			disc(pts[0])
			disc(pts[len(pts)-1])
		}
	}
	return out
}

// dashed cuts outlines into the pieces a dash pattern leaves visible.
func dashed(in []outline, pattern []float64, offset, scale float64) []outline {
	period := 0.0
	for _, piece := range pattern {
		period += math.Abs(piece) * scale
	}
	if period < 0.5 { // dashes too fine to see: a plain line
		return in
	}
	var out []outline
	for _, line := range in {
		pts := line.points
		if line.closed && len(pts) > 1 {
			pts = append(append([]point{}, pts...), pts[0])
		}
		// Where in the pattern the line starts.
		index, left := 0, 0.0
		travelled := math.Mod(math.Mod(offset*scale, period)+period, period)
		for {
			piece := math.Abs(pattern[index]) * scale
			if travelled < piece {
				left = piece - travelled
				break
			}
			travelled -= piece
			index = (index + 1) % len(pattern)
		}
		var current []point
		if index%2 == 0 && len(pts) > 0 {
			current = []point{pts[0]}
		}
		pieces := 0
		for i := 0; i+1 < len(pts) && pieces < 4000; i++ {
			a, b := pts[i], pts[i+1]
			remaining := dist(a, b)
			for remaining > left && pieces < 4000 {
				t := left / remaining
				a = point{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t}
				remaining -= left
				if index%2 == 0 {
					out = append(out, outline{points: append(current, a)})
					current = nil
				} else {
					current = []point{a}
				}
				index = (index + 1) % len(pattern)
				left = math.Abs(pattern[index]) * scale
				if left <= 0 {
					left = 1e-9
				}
				pieces++
			}
			left -= remaining
			if index%2 == 0 {
				current = append(current, b)
			}
		}
		if len(current) > 1 {
			out = append(out, outline{points: current})
		}
	}
	return out
}

// ------------------------------------------------------------------ paint

type paint struct {
	none  bool
	ref   string // id of a gradient
	color color.NRGBA
}

type gradient struct {
	radial bool
	stops  []stop
	// from user space of the shape to gradient space, where a linear
	// gradient runs along x from 0 to 1 and a radial one has radius 1
	toUnit matrix
}

type stop struct {
	at    float64
	color color.NRGBA
}

func (g *gradient) ColorModel() color.Model { return color.RGBAModel }
func (g *gradient) Bounds() image.Rectangle { return image.Rect(-1e9, -1e9, 1e9, 1e9) }
func (g *gradient) At(x, y int) color.Color {
	p := g.toUnit.apply(point{float64(x) + 0.5, float64(y) + 0.5})
	t := p.x
	if g.radial {
		t = math.Hypot(p.x, p.y)
	}
	return premultiplied(g.colorAt(t))
}

func (g *gradient) colorAt(t float64) color.NRGBA {
	if len(g.stops) == 0 {
		return color.NRGBA{}
	}
	if t <= g.stops[0].at {
		return g.stops[0].color
	}
	for i := 1; i < len(g.stops); i++ {
		a, b := g.stops[i-1], g.stops[i]
		if t <= b.at {
			if b.at <= a.at {
				return b.color
			}
			f := (t - a.at) / (b.at - a.at)
			mix := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*f)) }
			return color.NRGBA{mix(a.color.R, b.color.R), mix(a.color.G, b.color.G), mix(a.color.B, b.color.B), mix(a.color.A, b.color.A)}
		}
	}
	return g.stops[len(g.stops)-1].color
}

func premultiplied(c color.NRGBA) color.RGBA {
	a := uint32(c.A)
	return color.RGBA{uint8(uint32(c.R) * a / 255), uint8(uint32(c.G) * a / 255), uint8(uint32(c.B) * a / 255), c.A}
}

// --------------------------------------------------------------- renderer

type style struct {
	fill, stroke               paint
	strokeWidth                float64
	linecap, linejoin          string
	miterLimit                 float64
	opacity                    float64 // of this element and everything above it
	fillOpacity, strokeOpacity float64
	fontSize                   float64
	bold, mono, italic         bool
	anchor, baseline           string
	dash                       []float64
	dashOffset                 float64
}

type renderer struct {
	target *image.RGBA
	ids    map[string]*node
	width  float64 // of the viewBox, for percentages
	height float64
}

// RenderSVG draws an SVG document onto a black square of Side pixels. The
// picture is scaled so that its width fills the square, and centred.
func RenderSVG(source string) (*image.RGBA, error) {
	root, ids, err := parseSVG(source)
	if err != nil {
		return nil, err
	}
	target := image.NewRGBA(image.Rect(0, 0, Side, Side))
	draw.Draw(target, target.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)

	box := numbers(root.attrs["viewBox"])
	if len(box) != 4 || box[2] <= 0 || box[3] <= 0 {
		w, h := length(root.attrs["width"], Side, Side), length(root.attrs["height"], Side, Side)
		if w <= 0 || h <= 0 {
			w, h = Side, Side
		}
		box = []float64{0, 0, w, h}
	}
	scale := Side / box[2]
	ctm := matrix{scale, 0, 0, scale, -box[0] * scale, -box[1]*scale + (Side-box[3]*scale)/2}
	r := &renderer{target: target, ids: ids, width: box[2], height: box[3]}
	r.children(root, ctm, style{
		fill: paint{color: color.NRGBA{0, 0, 0, 255}}, stroke: paint{none: true},
		strokeWidth: 1, linecap: "butt", linejoin: "miter", miterLimit: 4,
		opacity: 1, fillOpacity: 1, strokeOpacity: 1, fontSize: 16, anchor: "start",
	}, 0)
	return target, nil
}

// length reads "12", "12px" or "50%" (of `whole`).
func length(text string, whole, fallback float64) float64 {
	text = strings.TrimSpace(text)
	if text == "" {
		return fallback
	}
	if strings.HasSuffix(text, "%") {
		if value, err := strconv.ParseFloat(strings.TrimSuffix(text, "%"), 64); err == nil {
			return value / 100 * whole
		}
		return fallback
	}
	for _, unit := range []string{"px", "pt", "em", "rem"} {
		text = strings.TrimSuffix(text, unit)
	}
	if value, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
		return value
	}
	return fallback
}

func (r *renderer) styled(n *node, s style) style {
	if v, ok := n.attrs["fill"]; ok {
		s.fill = parsePaint(v, s.fill)
	}
	if v, ok := n.attrs["stroke"]; ok {
		s.stroke = parsePaint(v, s.stroke)
	}
	if v, ok := n.attrs["stroke-width"]; ok {
		s.strokeWidth = length(v, r.width, s.strokeWidth)
	}
	if v, ok := n.attrs["stroke-linecap"]; ok {
		s.linecap = v
	}
	if v, ok := n.attrs["stroke-linejoin"]; ok {
		s.linejoin = v
	}
	if v, ok := n.attrs["stroke-dasharray"]; ok {
		s.dash = nil
		if pattern := numbers(v); len(pattern) > 0 && len(pattern) <= 16 {
			sum := 0.0
			for _, piece := range pattern {
				sum += math.Abs(piece)
			}
			if sum > 0 {
				if len(pattern)%2 == 1 { // an odd list counts twice over
					pattern = append(pattern, pattern...)
				}
				s.dash = pattern
			}
		}
	}
	if v, ok := n.attrs["stroke-dashoffset"]; ok {
		s.dashOffset = length(v, r.width, 0)
	}
	if v, ok := n.attrs["stroke-miterlimit"]; ok {
		s.miterLimit = length(v, 1, s.miterLimit)
	}
	unit := func(name string, was float64) float64 {
		v, ok := n.attrs[name]
		if !ok {
			return was
		}
		return math.Max(0, math.Min(1, length(v, 1, 1)))
	}
	s.opacity *= unit("opacity", 1)
	s.fillOpacity = unit("fill-opacity", s.fillOpacity)
	s.strokeOpacity = unit("stroke-opacity", s.strokeOpacity)
	if v, ok := n.attrs["font-size"]; ok {
		s.fontSize = length(v, s.fontSize, s.fontSize)
	}
	if v, ok := n.attrs["font-weight"]; ok {
		weight, err := strconv.Atoi(v)
		s.bold = v == "bold" || v == "bolder" || (err == nil && weight >= 600)
	}
	if v, ok := n.attrs["font-style"]; ok {
		s.italic = v == "italic" || v == "oblique"
	}
	if v, ok := n.attrs["font-family"]; ok {
		lower := strings.ToLower(v)
		s.mono = strings.Contains(lower, "mono") || strings.Contains(lower, "courier") || strings.Contains(lower, "consolas") || strings.Contains(lower, "menlo")
	}
	if v, ok := n.attrs["text-anchor"]; ok {
		s.anchor = v
	}
	for _, name := range []string{"dominant-baseline", "alignment-baseline"} {
		if v, ok := n.attrs[name]; ok {
			s.baseline = v
		}
	}
	return s
}

func (r *renderer) children(parent *node, ctm matrix, s style, depth int) {
	for _, child := range parent.children {
		r.element(child, ctm, s, depth+1)
	}
}

func (r *renderer) element(n *node, ctm matrix, inherited style, depth int) {
	if n.isText || depth > maxDepth || n.attrs["display"] == "none" || n.attrs["visibility"] == "hidden" {
		return
	}
	s := r.styled(n, inherited)
	if t := n.attrs["transform"]; t != "" {
		ctm = ctm.then(parseTransform(t))
	}
	num := func(name string, whole float64) float64 { return length(n.attrs[name], whole, 0) }
	form := &shape{ctm: ctm}
	switch n.name {
	case "g", "svg", "a", "switch":
		r.children(n, ctm, s, depth)
		return
	case "rect":
		rx, ry := length(n.attrs["rx"], r.width, -1), length(n.attrs["ry"], r.height, -1)
		if rx < 0 {
			rx = math.Max(ry, 0)
		}
		if ry < 0 {
			ry = rx
		}
		form.rect(num("x", r.width), num("y", r.height), num("width", r.width), num("height", r.height), rx, ry)
	case "circle":
		form.ellipse(num("cx", r.width), num("cy", r.height), num("r", r.width), num("r", r.width))
	case "ellipse":
		form.ellipse(num("cx", r.width), num("cy", r.height), num("rx", r.width), num("ry", r.height))
	case "line":
		form.moveTo(point{num("x1", r.width), num("y1", r.height)})
		form.lineTo(point{num("x2", r.width), num("y2", r.height)})
	case "polyline", "polygon":
		values := numbers(n.attrs["points"])
		for i := 0; i+1 < len(values); i += 2 {
			if i == 0 {
				form.moveTo(point{values[i], values[i+1]})
			} else {
				form.lineTo(point{values[i], values[i+1]})
			}
		}
		if n.name == "polygon" {
			form.close()
		}
	case "path":
		form.path(n.attrs["d"])
	case "text":
		r.text(n, ctm, s)
		return
	case "image":
		r.image(n, ctm, s)
		return
	default: // defs, gradients, style, title and whatever else: nothing to draw
		return
	}
	r.paintShape(form.outlines, ctm, s, n.name != "line")
}

func (r *renderer) paintShape(outlines []outline, ctm matrix, s style, fillable bool) {
	if len(outlines) == 0 {
		return
	}
	box := bounds(outlines, ctm)
	if fillable && !s.fill.none {
		r.fillOutlines(outlines, s.fill, s.opacity*s.fillOpacity, ctm, box)
	}
	if width := s.strokeWidth * ctm.scale(); !s.stroke.none && width > 0 {
		lines := outlines
		if len(s.dash) > 0 {
			lines = dashed(outlines, s.dash, s.dashOffset, ctm.scale())
		}
		r.fillOutlines(stroked(lines, width, s.linecap, s.linejoin, s.miterLimit), s.stroke, s.opacity*s.strokeOpacity, ctm, box)
	}
}

// bounds gives the box round a shape in its own (user) space, which is what
// gradients measure themselves against.
func bounds(outlines []outline, ctm matrix) [4]float64 {
	back, ok := ctm.inverse()
	if !ok {
		return [4]float64{0, 0, 1, 1}
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, o := range outlines {
		for _, p := range o.points {
			u := back.apply(p)
			x0, y0, x1, y1 = math.Min(x0, u.x), math.Min(y0, u.y), math.Max(x1, u.x), math.Max(y1, u.y)
		}
	}
	return [4]float64{x0, y0, x1 - x0, y1 - y0}
}

func (r *renderer) fillOutlines(outlines []outline, p paint, opacity float64, ctm matrix, box [4]float64) {
	if opacity <= 0 {
		return
	}
	z := vector.NewRasterizer(Side, Side)
	z.DrawOp = draw.Over
	drawn := false
	for _, o := range outlines {
		if len(o.points) < 2 {
			continue
		}
		for i, pt := range o.points {
			// Far outside, coordinates only cost time; keep them sane.
			x := float32(math.Max(-4*Side, math.Min(5*Side, pt.x)))
			y := float32(math.Max(-4*Side, math.Min(5*Side, pt.y)))
			if i == 0 {
				z.MoveTo(x, y)
			} else {
				z.LineTo(x, y)
			}
		}
		z.ClosePath()
		drawn = true
	}
	if !drawn {
		return
	}
	var source image.Image
	if p.ref != "" {
		g := r.gradient(p.ref, ctm, box, opacity, 0)
		if g == nil {
			return
		}
		source = g
	} else {
		c := p.color
		c.A = uint8(math.Round(float64(c.A) * opacity))
		source = image.NewUniform(premultiplied(c))
	}
	z.Draw(r.target, r.target.Bounds(), source, image.Point{})
}

func (r *renderer) gradient(id string, ctm matrix, box [4]float64, opacity float64, depth int) *gradient {
	n := r.ids[id]
	if n == nil || depth > 4 || (n.name != "linearGradient" && n.name != "radialGradient") {
		return nil
	}
	// A gradient may borrow what it does not say itself from another.
	attr := func(name string) (string, bool) {
		for at, hops := n, 0; at != nil && hops < 5; hops++ {
			if v, ok := at.attrs[name]; ok {
				return v, true
			}
			at = r.ids[strings.TrimPrefix(at.attrs["href"], "#")]
		}
		return "", false
	}
	stopsOf := n
	for hops := 0; stopsOf != nil && hops < 5 && !hasStops(stopsOf); hops++ {
		stopsOf = r.ids[strings.TrimPrefix(stopsOf.attrs["href"], "#")]
	}
	if stopsOf == nil {
		return nil
	}
	g := &gradient{radial: n.name == "radialGradient"}
	for _, child := range stopsOf.children {
		if child.name != "stop" {
			continue
		}
		c, ok := parseColor(child.attrs["stop-color"])
		if !ok {
			c = color.NRGBA{0, 0, 0, 255}
		}
		alpha := math.Max(0, math.Min(1, length(child.attrs["stop-opacity"], 1, 1))) * opacity
		c.A = uint8(math.Round(float64(c.A) * alpha))
		at := math.Max(0, math.Min(1, length(child.attrs["offset"], 1, 0)))
		if len(g.stops) > 0 && at < g.stops[len(g.stops)-1].at {
			at = g.stops[len(g.stops)-1].at
		}
		g.stops = append(g.stops, stop{at, c})
	}
	// From gradient units to device pixels...
	units := ctm
	if v, _ := attr("gradientUnits"); v != "userSpaceOnUse" {
		if box[2] <= 0 || box[3] <= 0 {
			return nil
		}
		units = units.then(matrix{box[2], 0, 0, box[3], box[0], box[1]})
	}
	if v, ok := attr("gradientTransform"); ok {
		units = units.then(parseTransform(v))
	}
	get := func(name string, fallback float64) float64 {
		v, ok := attr(name)
		if !ok {
			return fallback
		}
		return length(v, 1, fallback)
	}
	var shape matrix
	if g.radial {
		cx, cy, radius := get("cx", 0.5), get("cy", 0.5), get("r", 0.5)
		if radius <= 0 {
			return nil
		}
		shape = matrix{radius, 0, 0, radius, cx, cy}
	} else {
		x1, y1, x2, y2 := get("x1", 0), get("y1", 0), get("x2", 1), get("y2", 0)
		dx, dy := x2-x1, y2-y1
		if dx == 0 && dy == 0 {
			return nil
		}
		shape = matrix{dx, dy, -dy, dx, x1, y1}
	}
	// ...and back again, which is what colouring a pixel needs.
	inverse, ok := units.then(shape).inverse()
	if !ok {
		return nil
	}
	g.toUnit = inverse
	return g
}

func hasStops(n *node) bool {
	for _, child := range n.children {
		if child.name == "stop" {
			return true
		}
	}
	return false
}

// image draws an embedded PNG or JPEG ("data:" addresses only: the server
// fetches nothing).
func (r *renderer) image(n *node, ctm matrix, s style) {
	href := n.attrs["href"]
	_, data, ok := strings.Cut(href, ";base64,")
	if !ok || !strings.HasPrefix(href, "data:image/") {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
	if err != nil {
		return
	}
	if config, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || config.Width*config.Height > 16_000_000 {
		return
	}
	picture, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}
	size := picture.Bounds().Size()
	if size.X == 0 || size.Y == 0 {
		return
	}
	x, y := length(n.attrs["x"], r.width, 0), length(n.attrs["y"], r.height, 0)
	w, h := length(n.attrs["width"], r.width, float64(size.X)), length(n.attrs["height"], r.height, float64(size.Y))
	sx, sy := w/float64(size.X), h/float64(size.Y)
	if n.attrs["preserveAspectRatio"] != "none" {
		// Whole picture visible, centred in its box; "slice" fills the box
		// instead (what sticks out is not cut off, though).
		fit := math.Min(sx, sy)
		if strings.Contains(n.attrs["preserveAspectRatio"], "slice") {
			fit = math.Max(sx, sy)
		}
		x += (w - float64(size.X)*fit) / 2
		y += (h - float64(size.Y)*fit) / 2
		sx, sy = fit, fit
	}
	m := ctm.then(matrix{sx, 0, 0, sy, x, y}).then(matrix{1, 0, 0, 1, -float64(picture.Bounds().Min.X), -float64(picture.Bounds().Min.Y)})
	var options *xdraw.Options
	if s.opacity < 1 {
		options = &xdraw.Options{SrcMask: image.NewUniform(color.Alpha{uint8(math.Round(s.opacity * 255))})}
	}
	xdraw.CatmullRom.Transform(r.target, f64.Aff3{m.a, m.c, m.e, m.b, m.d, m.f}, picture, picture.Bounds(), xdraw.Over, options)
}
