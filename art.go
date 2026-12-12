package main

import (
	"image"
	"image/color"

	"time"
)

// Scene coordinates are half resolution. Every landscape pixel is a crisp 2x2 block.
type canvas struct{ *image.RGBA }

func rgb(hex int) color.RGBA { return color.RGBA{byte(hex >> 16), byte(hex >> 8), byte(hex), 255} }
func (c canvas) box(x, y, w, h, col int) {
	r := image.Rect(x, y, x+w, y+h).Intersect(c.Bounds())
	if r.Empty() {
		return
	}
	p := rgb(col)
	for i := r.Min.Y; i < r.Max.Y; i++ {
		row := c.Pix[i*c.Stride+r.Min.X*4 : i*c.Stride+r.Max.X*4]
		for j := 0; j < len(row); j += 4 {
			row[j], row[j+1], row[j+2], row[j+3] = p.R, p.G, p.B, 255
		}
	}
}
func (c canvas) dot(x, y, col int) { c.box(x, y, 1, 1, col) }
func mix(a, b, n, d int) int {
	v := 0
	for s := 0; s <= 16; s += 8 {
		v |= (((a>>s&255)*(d-n) + (b>>s&255)*n) / d) << s
	}
	return v
}
func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
func noise(x int) int { v := uint32(x) * 2654435761; return int((v ^ (v >> 16)) & 0xffff) }
func (c canvas) disk(x, y, r, col int) {
	for a := -r; a <= r; a++ {
		for b := -r; b <= r; b++ {
			if a*a+b*b <= r*r+r/2 {
				c.dot(x+a, y+b, col)
			}
		}
	}
}
func rain(code int) bool { return code >= 50 && code <= 69 || code >= 80 && code <= 82 || code >= 95 }
func snow(code int) bool { return code >= 70 && code <= 79 || code == 85 || code == 86 }
func (c canvas) sky(t time.Time, w Weather, frame int) {
	season := int(t.Month()) % 12 / 3
	top, horizon := 0x2874b0, 0xffd9ab
	if season == 2 {
		top, horizon = 0x126eaf, 0x9aebe6
	}
	if season == 3 {
		top, horizon = 0x6b64a0, 0xffb16e
	}
	if t.Hour() < 7 || t.Hour() >= 16 {
		top, horizon = 0x544380, 0xff996b
	}
	if w.Code >= 3 {
		top, horizon = 0x455f80, 0xb9cbd5
	}
	if w.Night {
		top, horizon = 0x161d46, 0x73548b
	}
	for y := 0; y < 50; y++ {
		c.box(0, y, 240, 1, mix(top, horizon, min(y/3, 11), 11))
	}
	if w.Night {
		for i := 0; i < 45; i++ {
			c.dot(noise(i)%240, noise(i+8)%24, 0xffe7b6)
		}
	}
	if w.Code < 3 {
		c.disk(150, 13, 7, 0xffe2a6)
		c.disk(150, 13, 6, 0xfff7c4)
		if w.Night {
			c.disk(147, 11, 6, mix(top, horizon, 3, 11))
		}
	}
	for i := 0; i < 8; i++ {
		x, y := (noise(i+4)+frame/5)%307-45, 12+noise(i+5)%15
		light := mix(horizon, 0xfff9eb, 2, 3)
		if w.Night || w.Code >= 3 {
			light = mix(horizon, top, 1, 2)
		}
		c.box(x, y, 29, 1, light)
		c.box(x+3, y-1, 20, 1, light)
		c.box(x+8, y-2, 11, 1, light)
		c.box(x+11, y-3, 5, 1, light)
	}
	// Fuji's broken snow line, distant hills and the Yokohama waterfront.
	for i := -42; i <= 42; i++ {
		x := 126 + i
		y := 12 + max(0, abs(i)-4)*3/5 + noise(x)%2
		shade := mix(top, 0x584d86, 2, 3)
		if i < 0 {
			shade = mix(shade, horizon, 1, 3)
		}
		if y < 42 {
			c.box(x, y, 1, 42-y, shade)
		}
		if abs(i) < 14+noise(x)%4 {
			c.box(x, y, 1, 1+noise(x+3)%4+max(0, 5-abs(i)/2), mix(0xfffaff, shade, 1, 4))
		}
	}
	for x := 0; x < 240; x++ {
		h := noise(x/5)%5 + noise(x)%2
		c.box(x, 33-h, 1, 10, mix(top, 0x483858, 1, 2))
	}
	far := mix(top, 0x28274c, 2, 3)
	for i := 0; i < 37; i++ {
		x, y := i*7, 25+noise(i)%10
		if i == 24 {
			y = 15
			c.box(x+1, y-1, 5, 2, far)
			c.box(x+4, y-4, 1, 5, far)
		}
		c.box(x, y, 6, 39-y, far)
		for yy := y + 2; yy < 38; yy += 3 {
			for xx := x + 1; xx < x+6; xx += 2 {
				if noise(xx*yy)%3 == 0 {
					col := 0x8ab5ca
					if w.Night {
						col = 0xffc76a
					}
					c.dot(xx, yy, col)
				}
			}
		}
	}
	for i := 0; i < 17; i++ {
		x, y := i*15-3, 32+noise(i+9)%4
		c.box(x, y, 13, 8, 0x47435b)
		c.box(x+1, y, 7, 7, 0xbc7a63)
		for n := 0; n < 4; n++ {
			c.box(x+n-1, y-n, 15-n*2, 1, 0x292b49)
		}
		c.box(x+2, y+2, 2, 2, 0xffca75)
		c.box(x+5, y+2, 2, 2, 0xfbe5ab)
	}
	// Catenary wires and steel railway viaduct.
	for x := 0; x < 240; x++ {
		k := x%62 - 31
		c.dot(x, 27-k*k/260, 0x343252)
		c.dot(x, 29, 0x343252)
	}
	for x := 0; x < 240; x += 62 {
		c.box(x, 22, 2, 20, 0x242740)
		c.box(x-4, 23, 10, 1, 0x242740)
		c.box(x+4, 24, 1, 5, 0x343252)
	}
	c.box(0, 40, 240, 10, 0x1b2338)
	c.box(0, 41, 240, 1, 0xb67057)
	c.box(0, 43, 240, 2, 0x484358)
	for x := 0; x < 240; x += 22 {
		c.box(x, 45, 4, 5, 0x383248)
		c.box(x-2, 45, 8, 1, 0x514259)
	}
	// Silver commuter train with a sky blue Keihin-Tohoku stripe.
	x := 31 + (frame+95)%375 - 95
	for car := 0; car < 4; car++ {
		a := x + car*34
		c.box(a+3, 39, 4, 2, 0x101e35)
		c.box(a+26, 39, 4, 2, 0x101e35)
		c.box(a+3, 30, 25, 1, 0x7684a4)
		c.box(a, 31, 33, 9, 0x9dabbe)
		c.box(a+1, 31, 31, 8, 0xe0e0d2)
		c.box(a, 37, 33, 2, 0x0a9dd7)
		for j := 1; j < 30; j += 8 {
			c.box(a+j, 32, 3, 7, 0x9eaac1)
			c.box(a+j, 33, 2, 3, 0x294567)
			glass := 0x284366
			if w.Night {
				glass = 0xffca72
			}
			c.box(a+j+4, 33, 3, 3, glass)
			c.dot(a+j+4, 33, 0x9bd0cf)
		}
		if car == 3 {
			c.box(a+29, 32, 4, 5, 0x182d4c)
			c.box(a+32, 37, 2, 1, 0xfff99e)
		}
	}
	leaves := [][3]int{{0x284566, 0x527798, 0xd1e6ef}, {0x973f69, 0xe57598, 0xffbfca}, {0x175365, 0x269479, 0xa1d064}, {0x873455, 0xe45135, 0xffaf37}}[season]
	for i, x := range []int{1, 11, 20, 221, 231, 239, 194, 43, 82, 166} {
		y := 34 + i%3*3
		if i >= 6 {
			y = 49
		}
		c.box(x-1, y, 2, 21, 0x191e38)
		for j := 0; j < 10; j++ {
			a, b := x+noise(i*32+j)%14-7, y+noise(i*12+j)%12-6
			for k, col := range leaves {
				if w.Night {
					col = mix(col, 0x1c1c43, 1, 2)
				}
				c.disk(a, b-k*2, 5-k, col)
				c.dot(a-4, b-k*2, col)
			}
		}
	}
	if rain(w.Code) || snow(w.Code) || season == 1 || season == 3 {
		count := 15
		if w.Code >= 50 {
			count = 100
		}
		for i := 1; i <= count; i++ {
			x := (noise(i*25) + frame/2) % 240
			y := (noise(i*83) + frame) % 50
			switch {
			case rain(w.Code):
				c.box(x, (y+frame*2)%50, 1, 3, 0x9ac6e1)
			case snow(w.Code):
				c.dot(x, y, 0xf6faff)
			default:
				c.box(x, y, 2, 1, leaves[2])
			}
		}
	}
}
func (c canvas) scene(t time.Time, w Weather, frame int) {
	small := canvas{image.NewRGBA(image.Rect(0, 0, 240, 50))}
	small.sky(t, w, frame)
	for y := 0; y < 50; y++ {
		for x := 0; x < 240; x++ {
			col := small.RGBAAt(x, y)
			for yy := y * 2; yy < y*2+2; yy++ {
				c.SetRGBA(2*x, yy, col)
				c.SetRGBA(2*x+1, yy, col)
			}
		}
	}
	// Shade only the sky behind the clock, date and temperature.
	for y := 0; y < 60; y++ {
		for x := 0; x < 480; x++ {
			a := max(0, min(170, (212-x)*4, (60-y)*9))
			a = max(a, min(160, (x-337)*4, (58-y)*9))
			if a > 0 {
				p := c.RGBAAt(x, y)
				c.SetRGBA(x, y, rgb(mix(int(p.R)<<16|int(p.G)<<8|int(p.B), 0x07132e, a, 255)))
			}
		}
	}
}
