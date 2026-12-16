package main

// The enchanted ceiling: a clock face that shows the sky over a place as it
// is right now. Stars and the moon in its phase at night, the sun by day,
// clouds, rain and snow as the weather has them, and a few floating candles.
//
// Unlike the other faces it moves all the time, so it does not count the
// seconds: it is a short loop of pictures, drawn anew every minute.

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Sky is the weather a face needs.
type Sky struct {
	Known       bool      // false until the weather has been fetched
	Code        int       // WMO weather code
	Day         bool      // the sun is up
	Temperature float64   // °C
	Clouds      float64   // share of the sky covered, 0..1
	Sunrise     time.Time // today's; zero if unknown
	Sunset      time.Time
}

const skyFrames = 12 // one loop
const skyFPS = 6

// What falls from the sky, by WMO code.
func (s Sky) rain() int { // 0 none, 1 light, 2 heavy
	switch {
	case s.Code >= 51 && s.Code <= 57, s.Code == 61, s.Code == 80:
		return 1
	case s.Code >= 63 && s.Code <= 67, s.Code == 81, s.Code == 82, s.Code >= 95:
		return 2
	}
	return 0
}

func (s Sky) snow() int {
	switch {
	case s.Code == 71, s.Code == 77, s.Code == 85:
		return 1
	case s.Code >= 73 && s.Code <= 75, s.Code == 86:
		return 2
	}
	return 0
}

func (s Sky) fog() bool     { return s.Code == 45 || s.Code == 48 }
func (s Sky) thunder() bool { return s.Code >= 95 }

// moonPhase gives the moon's age as a share of its cycle: 0 new, 0.5 full.
func moonPhase(now time.Time) float64 {
	const cycle = 29.530588853
	newMoon := time.Date(2000, 1, 6, 18, 14, 0, 0, time.UTC)
	age := math.Mod(now.Sub(newMoon).Hours()/24, cycle)
	if age < 0 {
		age += cycle
	}
	return age / cycle
}

// twilight says how far the sun is from the horizon, as it matters to the
// colours: 0 full night, 1 full day, in between around sunrise and sunset.
func (s Sky) light(now time.Time) float64 {
	if s.Sunrise.IsZero() || s.Sunset.IsZero() {
		if s.Day {
			return 1
		}
		return 0
	}
	const dusk = 40 * time.Minute // from horizon to full dark or full light
	ramp := func(d time.Duration) float64 { return math.Max(0, math.Min(1, 0.5+float64(d)/float64(2*dusk))) }
	return math.Min(ramp(now.Sub(s.Sunrise)), ramp(s.Sunset.Sub(now)))
}

type rgb struct{ r, g, b float64 }

func (c rgb) mix(d rgb, t float64) rgb {
	return rgb{c.r + (d.r-c.r)*t, c.g + (d.g-c.g)*t, c.b + (d.b-c.b)*t}
}
func (c rgb) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", int(c.r+0.5), int(c.g+0.5), int(c.b+0.5))
}

// A fixed scatter of stars: x, y, size. The same every night.
var starField = func() [][3]float64 {
	var stars [][3]float64
	seed := uint32(20261224)
	next := func() float64 {
		seed = seed*1664525 + 1013904223
		return float64(seed>>8) / float64(1<<24)
	}
	for len(stars) < 46 {
		x, y := 12+next()*216, 10+next()*150
		stars = append(stars, [3]float64{x, y, 0.6 + next()*next()*1.3})
	}
	return stars
}()

// skyPictures draws one loop of the ceiling for a moment and its weather.
func skyPictures(now time.Time, sky Sky, lang, note string) []string {
	light := sky.light(now)
	if !sky.Known {
		// No weather yet: go by the clock alone.
		hour := float64(now.Hour()) + float64(now.Minute())/60
		light = math.Max(0, math.Min(1, math.Min(hour-6.5, 19.5-hour)))
	}
	grey := math.Max(0, math.Min(1, (sky.Clouds-0.55)/0.4)) // how overcast
	if sky.fog() {
		grey = 1
	}
	// The sky's colours, top and bottom: night, the low sun, day; and all
	// of it greyer under cloud.
	nightTop, nightLow := rgb{6, 9, 28}, rgb{22, 30, 66}
	dayTop, dayLow := rgb{38, 116, 204}, rgb{150, 205, 245}
	glowTop, glowLow := rgb{58, 52, 110}, rgb{240, 140, 90}
	top, low := nightTop.mix(dayTop, light), nightLow.mix(dayLow, light)
	if glow := 1 - math.Abs(light-0.5)*2; glow > 0 && sky.Known {
		top, low = top.mix(glowTop, glow*0.8), low.mix(glowLow, glow*0.9)
	}
	overTop, overLow := rgb{20, 24, 34}.mix(rgb{118, 130, 144}, light), rgb{34, 40, 54}.mix(rgb{176, 186, 196}, light)
	top, low = top.mix(overTop, grey), low.mix(overLow, grey)
	// Ink for the time: pale on a dark sky, dark on a bright one.
	ink, soft := "#f4f1e6", "#c9cfe0"
	if middle := top.mix(low, 0.6); 0.3*middle.r+0.6*middle.g+0.1*middle.b > 120 {
		ink, soft = "#0d1b33", "#1d3558"
	}

	phase := moonPhase(now)
	var frames []string
	for k := 0; k < skyFrames; k++ {
		turn := 2 * math.Pi * float64(k) / skyFrames
		var b strings.Builder
		fmt.Fprintf(&b, `<defs><linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient></defs>`, top.hex(), low.hex())
		b.WriteString(`<rect width="240" height="240" fill="url(#sky)"/>`)

		// Stars, where it is dark and clear enough; a few of them twinkle.
		if dark := (1 - light) * (1 - grey); dark > 0.15 {
			for i, star := range starField {
				if float64(i%10)/10 < sky.Clouds*0.9 {
					continue // hidden behind cloud
				}
				shine := dark * (0.55 + 0.45*float64((i*7)%10)/10)
				if i%6 == 0 {
					shine *= 0.55 + 0.45*math.Sin(turn+float64(i))
				}
				fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="#ffffff" opacity="%.2f"/>`, star[0], star[1], star[2], shine)
			}
		}
		// The moon by night, in its phase; the sun by day.
		if grey < 0.85 {
			if light < 0.5 {
				b.WriteString(moon(172, 58, 17, phase, top.hex(), 1-grey))
			} else {
				fmt.Fprintf(&b, `<circle cx="172" cy="56" r="27" fill="#ffe89a" opacity="%.2f"/><circle cx="172" cy="56" r="18" fill="#ffd24a" opacity="%.2f"/>`, 0.35*(1-grey), 1-grey*0.8)
			}
		}
		// Clouds, as many as the sky has, swaying a little.
		shade := rgb{70, 78, 96}.mix(rgb{245, 247, 250}, light)
		if sky.rain() > 0 || sky.thunder() {
			shade = shade.mix(rgb{60, 66, 80}, 0.45)
		}
		clouds := []struct{ x, y, size float64 }{{66, 62, 1.0}, {150, 40, 0.8}, {196, 84, 0.9}, {104, 30, 0.7}, {36, 96, 0.8}, {128, 78, 1.1}}
		count := int(math.Round(sky.Clouds * float64(len(clouds))))
		if sky.rain() > 0 || sky.snow() > 0 {
			count = max(count, 4)
		}
		for i := 0; i < count && i < len(clouds); i++ {
			c := clouds[i]
			// (not while it rains or snows: enough is moving then)
			x := c.x
			if sky.rain() == 0 && sky.snow() == 0 {
				x += 3 * math.Sin(turn+float64(i)*1.7)
			}
			fmt.Fprintf(&b, `<g fill="%s" opacity="%.2f"><ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/><ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/><ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/></g>`,
				shade.hex(), 0.78+0.2*grey,
				x, c.y, 24*c.size, 10*c.size, x-12*c.size, c.y-6*c.size, 13*c.size, 9*c.size, x+9*c.size, c.y-8*c.size, 15*c.size, 11*c.size)
		}
		if sky.fog() {
			for i := 0; i < 4; i++ {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%d" width="260" height="13" rx="6" fill="#dfe5ea" opacity="0.28"/>`, -20+6*math.Sin(turn+float64(i)), 70+i*24)
			}
		}
		// Rain and snow fall through the loop and come round again.
		const fall = 132.0 // from the clouds to the candles
		if drops := sky.rain() * 8; drops > 0 {
			for i := 0; i < drops; i++ {
				x := 24 + math.Mod(float64(i)*47.3, 192)
				y := 74 + math.Mod(float64(i)*29.7+fall*float64(k)/skyFrames, fall)
				fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#bcd7f5" stroke-width="1.4" stroke-linecap="round" opacity="0.85"/>`, x, y, x-2, y+7)
			}
		}
		if flakes := sky.snow() * 8; flakes > 0 {
			for i := 0; i < flakes; i++ {
				// Half as fast as the loop: every flake has a twin half a
				// fall below it, so the loop still closes.
				for twin := 0.0; twin < 2; twin++ {
					x := 24 + math.Mod(float64(i)*53.9, 192) + 3*math.Sin(turn+float64(i))
					y := 70 + math.Mod(float64(i)*31.1+fall/2*(float64(k)/skyFrames+twin), fall)
					fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="#ffffff" opacity="0.9"/>`, x, y, 1.4+float64(i%3)*0.5)
				}
			}
		}
		if sky.thunder() && k == 3 {
			b.WriteString(`<path d="M150 70 l-14 26 h10 l-8 22 l24 -32 h-11 l9 -16 z" fill="#fff3b0"/>`)
		}
		// The candles of the hall, floating, their flames never still.
		for i, c := range []struct{ x, y float64 }{{30, 146}, {50, 190}, {190, 192}, {210, 148}} {
			y := c.y + 1.5*math.Sin(turn+float64(i)*1.9)
			flame := 5 + 1.2*math.Sin(2*turn+float64(i)*2.3)
			fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="5" height="15" rx="1" fill="#f2ead8"/>`, c.x-2.5, y)
			fmt.Fprintf(&b, `<ellipse cx="%.1f" cy="%.1f" rx="5.5" ry="7" fill="#ffb347" opacity="0.28"/>`, c.x, y-flame)
			fmt.Fprintf(&b, `<ellipse cx="%.1f" cy="%.1f" rx="2.2" ry="%.1f" fill="#ffd66b"/>`, c.x+0.5*math.Sin(2*turn+float64(i)), y-flame*0.75, flame*0.7)
		}
		// The time, and under it the temperature and the day.
		fmt.Fprintf(&b, `<text x="120" y="154" text-anchor="middle" font-size="58" font-weight="700" fill="%s">%s</text>`, ink, now.Format("15:04"))
		under := weekday(now, lang)
		if sky.Known {
			under = fmt.Sprintf("%.0f°  ·  %s", math.Round(sky.Temperature), under)
		}
		b.WriteString(line(180, 16, soft, under, false, false))
		if note != "" {
			b.WriteString(noteLine(202, soft, note))
		}
		frames = append(frames, `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240" viewBox="0 0 240 240">`+b.String()+`</svg>`)
	}
	return frames
}

// moon draws the moon at a phase (0 new, 0.25 first quarter, 0.5 full): the
// lit part is half a disc and half an ellipse, as it is in the sky.
func moon(cx, cy, r, phase float64, dark string, show float64) string {
	lit := "#f3efdc"
	if phase < 0.03 || phase > 0.97 {
		return fmt.Sprintf(`<circle cx="%g" cy="%g" r="%g" fill="none" stroke="%s" stroke-width="1" opacity="%.2f"/>`, cx, cy, r, lit, 0.4*show)
	}
	// Waxing: the right side is lit. The terminator is an ellipse whose
	// width goes from r (new) through 0 (quarter) to r (full).
	waxing := phase < 0.5
	width := r * math.Abs(math.Cos(phase*2*math.Pi))
	gibbous := phase > 0.25 && phase < 0.75
	side := 1
	if !waxing {
		side = 0
	}
	// the lit half disc
	half := fmt.Sprintf(`<path d="M%g %g A%g %g 0 0 %d %g %g Z" fill="%s"/>`, cx, cy-r, r, r, side, cx, cy+r, lit)
	bulge := fmt.Sprintf(`<ellipse cx="%g" cy="%g" rx="%.2f" ry="%g" fill="%s"/>`, cx, cy, width, r, map[bool]string{true: lit, false: dark}[gibbous])
	return fmt.Sprintf(`<g opacity="%.2f"><circle cx="%g" cy="%g" r="%g" fill="%s"/>%s%s</g>`, show, cx, cy, r, dark, half, bulge)
}
