package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/DotGothic16.ttf
var japanese []byte

const (
	ink   = 0x0c1727
	panel = 0x142238
	white = 0xf8f6e9
	muted = 0xacbfd1
	mint  = 0x6de6bd
	gold  = 0xffc563
	coral = 0xff7e6f
)

type Board struct {
	Config  Config
	Rail    *rail.Rail
	Trips   []rail.Journey
	Lines   []rail.Line
	Weather Weather
	Live    rail.Live
	Message string
	Final   time.Time
}

func (b Board) lastNotice(now time.Time) string {
	if b.Final.IsZero() || b.Final.Before(now) || b.Final.Sub(now) > 30*time.Minute {
		return ""
	}
	msg := "LAST TRAIN AT " + b.Final.In(jst).Format("15:04")
	if now.After(b.Final.Add(-time.Duration(b.Config.Walk) * time.Minute)) {
		msg += " / TOO LATE"
	}
	return msg
}

type renderer struct {
	canvas
	jp     font.Face
	glyphs map[rune]*image.Alpha
}

func newRenderer() *renderer {
	f, err := opentype.Parse(japanese)
	if err != nil {
		panic(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 16, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return &renderer{canvas{image.NewRGBA(image.Rect(0, 0, 480, 320))}, face, make(map[rune]*image.Alpha)}
}

func (r *renderer) text(x, y, col int, s string) {
	d := font.Drawer{Dst: r.RGBA, Src: image.NewUniform(rgb(col)), Face: basicfont.Face7x13, Dot: fixed.P(x, y+11)}
	d.DrawString(s)
}

// DotGothic16's 15-dot design starts at (31, 850) in a 1000-unit em.
// Align that corner to a pixel before snapping the coverage to a 1-bit mask.
func (r *renderer) glyph(ch rune) *image.Alpha {
	if m := r.glyphs[ch]; m != nil {
		return m
	}
	m := image.NewAlpha(image.Rect(0, 0, 16, 16))
	d := font.Drawer{Dst: m, Src: image.White, Face: r.jp, Dot: fixed.Point26_6{X: -32, Y: 870}}
	d.DrawString(string(ch))
	for i, v := range m.Pix {
		if v >= 128 {
			m.Pix[i] = 255
		} else {
			m.Pix[i] = 0
		}
	}
	r.glyphs[ch] = m
	return m
}

func (r *renderer) kanji(x, y, w, col int, s string) int {
	if w < 16 {
		return 0
	}
	a := []rune(s)
	if len(a) > w/16 {
		a = a[:w/16]
		a[len(a)-1] = '…'
	}
	src := image.NewUniform(rgb(col))
	for i, ch := range a {
		p := image.Pt(x+16*i, y)
		mask := r.glyph(ch)
		draw.DrawMask(r.RGBA, mask.Bounds().Add(p), src, image.Point{}, mask, image.Point{}, draw.Over)
	}
	return 16 * len(a)
}

var digits = [10][7]int{
	{14, 17, 17, 17, 17, 17, 14}, {4, 12, 4, 4, 4, 4, 14}, {14, 17, 1, 2, 4, 8, 31}, {30, 1, 1, 14, 1, 1, 30}, {2, 6, 10, 18, 31, 2, 2}, {31, 16, 16, 30, 1, 1, 30}, {14, 16, 16, 30, 17, 17, 14}, {31, 1, 2, 4, 8, 8, 8}, {14, 17, 17, 14, 17, 17, 14}, {14, 17, 17, 15, 1, 1, 14},
}

func (c canvas) number(x, y, scale, col int, s string) int {
	for _, a := range s {
		switch a {
		case ':':
			c.box(x, y+2*scale, scale, scale, col)
			c.box(x, y+5*scale, scale, scale, col)
			x += 2 * scale
		case '-':
			c.box(x, y+3*scale, 3*scale, scale, col)
			x += 4 * scale
		default:
			if a >= '0' && a <= '9' {
				for i, row := range digits[a-'0'] {
					for bit := 0; bit < 5; bit++ {
						if row&(16>>bit) != 0 {
							c.box(x+scale*bit, y+scale*i, scale, scale, col)
						}
					}
				}
			}
			x += 6 * scale
		}
	}
	return x
}

func (c canvas) icon(x, y, code int, night bool) {
	if code < 3 {
		if night {
			c.disk(x+10, y+10, 7, white)
			c.disk(x+7, y+7, 6, panel)
		} else {
			for _, pt := range [][2]int{{-9, 0}, {9, 0}, {0, 9}, {0, -9}, {6, 6}, {-6, 6}, {6, -6}, {-6, -6}} {
				c.box(x+10+pt[0], y+10+pt[1], 2, 2, gold)
			}
			c.disk(x+11, y+11, 6, gold)
		}
	}
	if code > 0 {
		c.disk(x+6, y+12, 4, muted)
		c.disk(x+12, y+9, 6, white)
		c.disk(x+18, y+12, 4, white)
		c.box(x+5, y+11, 14, 6, white)
		if rain(code) || snow(code) {
			for i := 5; i <= 17; i += 6 {
				if rain(code) {
					c.box(x+i, y+18, 2, 4, 0x70cfff)
				} else {
					c.box(x+i, y+19, 2, 2, white)
				}
			}
		}
	}
}

func lineColor(l rail.Line) int {
	v, e := strconv.ParseUint(l.Color, 16, 24)
	if e != nil || v == 0 {
		return white
	}
	return int(v)
}

func (r *renderer) badge(x, y int, l rail.Line) {
	r.box(x, y, 23, 16, lineColor(l))
	r.text(x+5, y+1, ink, l.Code)
}

func (r *renderer) countdown(x, y, col int, d time.Duration) {
	v := max(0, int((d+time.Second-1)/time.Second))
	if v == 0 {
		r.text(x, y+4, col, "GO NOW")
		return
	}
	a, b, u1, u2 := v/60, v%60, "m", "s"
	if v >= 3600 {
		a, b, u1, u2 = v/3600, v/60%60, "h", "m"
	}
	if a > 0 {
		x = r.number(x, y, 3, col, strconv.Itoa(a))
		r.text(x-1, y+8, col, u1)
		x += 11
	} else {
		r.text(x, y+5, col, "IN")
		x += 19
	}
	x = r.number(x, y, 3, col, strconv.Itoa(b))
	r.text(x-1, y+8, col, u2)
}

func (r *renderer) departure(b Board, j rail.Journey, now time.Time, y int) {
	d := j.Leave.Sub(now)
	col := mint
	if d <= 3*time.Minute {
		col = gold
	}
	if d <= time.Minute {
		col = coral
	}
	bg := panel
	if j.Highlight(now) {
		bg = 0x492137
		col = gold
	}
	r.box(0, y, 480, 56, bg)
	r.box(0, y, 4, 56, col)
	r.text(13, y+5, col, "LEAVE "+j.Leave.Format("15:04"))
	r.countdown(13, y+24, col, d)
	r.box(105, y+9, 1, 38, 0x334359)
	leg := j.Legs[0]
	depart := "DEPART"
	if leg.Depart.Day() != now.Day() {
		depart = "DEPART +1"
	}
	r.text(118, y+5, muted, depart)
	r.number(118, y+24, 3, white, leg.Depart.Format("15:04"))
	l := b.Rail.Lines[leg.Train.Line]
	if strings.HasPrefix(leg.Train.Next, "JR-East.Yokohama.") {
		l = b.Rail.Lines["JR-East.Yokohama"]
	}
	r.badge(210, y+8, l)
	r.kanji(240, y+7, 127, white, leg.Train.Head)
	if j.Highlight(now) {
		r.box(384, y+7, 84, 18, gold)
		r.text(391, y+9, ink, "LAST TRAIN")
		r.box(0, y, 480, 1, gold)
		r.box(0, y+55, 480, 1, gold)
		r.box(478, y, 2, 56, gold)
	} else {
		r.text(386, y+9, muted, "ARR "+rail.Arrival(j).Format("15:04"))
	}
	x := 210
	if v := b.Live.Delay[leg.Train.ID]; v > 0 && rail.ServiceDate(now) == rail.ServiceDate(leg.Depart) {
		r.text(x, y+32, coral, fmt.Sprintf("+%dm", v))
		x += 37
	}
	var changes []rail.Leg
	for i, leg := range j.Legs {
		if i > 0 && !j.Legs[i-1].Through {
			changes = append(changes, leg)
		}
	}
	if len(changes) == 0 {
		r.text(x, y+32, mint, "DIRECT")
		return
	}
	r.text(x, y+32, muted, "VIA")
	x += 29
	for i, leg := range changes {
		space := (476 - x) / (len(changes) - i)
		x += r.kanji(x, y+30, space-35, white, b.Rail.Stations[leg.From].Name) + 4
		r.badge(x, y+30, b.Rail.Lines[leg.Train.Line])
		x += 31
	}
}

func (r *renderer) render(b Board, now time.Time, frame int) *image.RGBA {
	now = now.In(jst)
	b.Live = b.Live.Current(now)
	for len(b.Trips) > 0 && b.Trips[0].Leave.Before(now.Truncate(time.Second)) {
		b.Trips = b.Trips[1:]
	}
	r.box(0, 0, 480, 320, ink)
	w := b.Weather
	valid := rail.Fresh(now, w.At, 90*time.Minute)
	if !valid {
		w = Weather{Night: now.Hour() < 6 || now.Hour() >= 18, Code: 3}
	}
	r.scene(now, w, frame)
	r.number(12, 10, 5, white, now.Format("15:04"))
	r.number(145, 24, 3, white, now.Format("05"))
	r.box(9, 47, 87, 15, ink)
	r.text(14, 48, white, strings.ToUpper(now.Format("Mon 02 Jan")))
	if valid {
		r.icon(374, 13, w.Code, w.Night)
		s := strconv.Itoa(w.Temp)
		x := 456 - 18*len(s)
		end := r.number(x, 13, 3, white, s)
		r.box(end, 13, 4, 4, white)
		r.text(end+6, 19, white, "C")
		condition := "CLEAR"
		switch {
		case w.Code >= 95:
			condition = "STORM"
		case rain(w.Code):
			condition = "RAIN"
		case snow(w.Code):
			condition = "SNOW"
		case w.Code >= 45:
			condition = "FOG"
		case w.Code > 0:
			condition = "CLOUDY"
		}
		x = 466 - len(condition)*7
		r.box(x-5, 39, len(condition)*7+10, 15, ink)
		r.text(x, 40, white, condition)
	} else {
		r.text(383, 20, white, "WEATHER --")
	}
	if b.Rail == nil {
		r.text(15, 150, white, b.Message)
		return r.RGBA
	}
	a := b.Rail.Stations[b.Config.From]
	z := b.Rail.Stations[b.Config.To]
	notice := b.lastNotice(now)
	width := 101
	if len(notice) > 20 {
		width = 98
	}
	x := 13 + r.kanji(13, 106, width, white, a.Name)
	r.box(x+9, 114, 21, 2, mint)
	for i := 0; i < 5; i++ {
		r.box(x+29-i, 114-i, 2, 2, mint)
		r.box(x+29-i, 114+i, 2, 2, mint)
	}
	destWidth := 136
	if len(notice) > 20 {
		destWidth = 98
	}
	r.kanji(x+41, 106, destWidth, white, z.Name)
	if notice != "" {
		start := 468 - len(notice)*7
		r.box(start-6, 105, 7*len(notice)+12, 20, gold)
		r.text(start, 108, ink, notice)
	} else {
		r.text(375, 108, muted, fmt.Sprintf("%3d MIN WALK", b.Config.Walk))
		if b.Live.Worst == nil {
			r.text(292, 108, gold, "SCHEDULE")
		} else if b.Live.Notices == nil {
			r.text(292, 108, gold, "ALERTS --")
		}
	}
	for i, j := range b.Trips {
		if i < 2 {
			r.departure(b, j, now, 130+i*58)
		}
	}
	if len(b.Trips) == 0 {
		r.text(16, 171, white, b.Message)
	}
	if len(b.Trips) == 1 {
		r.text(16, 207, muted, "NO SECOND CONNECTION FOUND")
	}
	lines := b.Lines
	if len(lines) > 5 {
		start := int(now.Unix()/6) % ((len(lines) + 4) / 5) * 5
		lines = lines[start:min(start+5, len(lines))]
	}
	for i, l := range lines {
		x := 10 + i*460/len(lines)
		r.badge(x, 252, l)
		status, col := "--", muted
		if v, ok := b.Live.Worst[l.ID]; ok {
			status, col = "OK", mint
			if v > 0 {
				status, col = fmt.Sprintf("+%dm", v), gold
			} else if b.Live.Notices == nil {
				status, col = "--", muted
			}
		}
		if b.Live.LineCancel[l.ID] {
			status, col = "CXL", coral
		}
		if _, ok := b.Live.Notices[l.ID]; ok {
			status, col = "ALERT", coral
		}
		r.text(x+30, 253, col, status)
	}
	r.box(0, 276, 480, 44, panel)
	if valid {
		for i, offset := range []int{1, 4, 8} {
			target := now.Truncate(time.Hour).Add(time.Duration(offset) * time.Hour)
			for _, h := range w.Hours {
				if h.At.Equal(target) {
					x := i*160 + 10
					if i > 0 {
						r.box(x-10, 285, 1, 26, 0x31445b)
					}
					r.text(x, 291, muted, h.At.Format("15h"))
					r.icon(x+32, 286, h.Code, h.At.Hour() < 6 || h.At.Hour() >= 18)
					r.text(x+64, 291, white, fmt.Sprintf("%d C", h.Temp))
					r.text(x+108, 291, 0x85d7ff, fmt.Sprintf("%d%%", h.Rain))
				}
			}
		}
	} else {
		r.text(12, 291, muted, "FORECAST UNAVAILABLE")
	}
	return r.RGBA
}

func encodePNG(img image.Image) []byte {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	enc.Encode(&b, img)
	return b.Bytes()
}
