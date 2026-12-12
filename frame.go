package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type screen struct {
	memory              []byte
	stride, bpp, offset int
	red, green, blue    field
	light               string
	maxLight, last      int
}
type field struct{ Offset, Bits, Reverse uint32 }

func (f field) pack(v byte) uint32 { return (uint32(v) >> (8 - f.Bits)) << f.Offset }

func (s *screen) backlight(dir string) error {
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "max_brightness"))
	if err != nil {
		return err
	}
	maxValue, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || maxValue < 1 {
		return fmt.Errorf("invalid max_brightness")
	}
	s.maxLight = maxValue
	s.light = filepath.Join(dir, "brightness")
	return nil
}

// Compare the actual framebuffer so console writes (including an erased
// cursor) are repaired even if the board itself hasn't changed.
func (s *screen) show(img *image.RGBA, c Config, now time.Time) error {
	level := c.Brightness
	if c.Dim && (now.Hour() >= 22 || now.Hour() < 6) {
		level = max(5, level/4)
	}
	if s.light != "" {
		if s.last != level {
			err := os.WriteFile(s.light, []byte(strconv.Itoa(max(1, level*s.maxLight/100))), 0644)
			if err != nil {
				return err
			}
			s.last = level
		}
		level = 100
	}
	var row [480 * 4]byte
	for y := 0; y < 320; y++ {
		src := img.Pix[y*img.Stride:][:480*4]
		for x := 0; x < 480; x++ {
			p := src[x*4:]
			v := s.red.pack(byte(int(p[0])*level/100)) | s.green.pack(byte(int(p[1])*level/100)) | s.blue.pack(byte(int(p[2])*level/100))
			i := x * s.bpp
			row[i], row[i+1] = byte(v), byte(v>>8)
			if s.bpp == 4 {
				row[i+2], row[i+3] = byte(v>>16), 255
			}
		}
		n := 480 * s.bpp
		offset := s.offset + y*s.stride
		old := s.memory[offset:][:n]
		if bytes.Equal(old, row[:n]) {
			continue
		}
		lo, hi := 0, n
		for old[lo] == row[lo] {
			lo++
		}
		for old[hi-1] == row[hi-1] {
			hi--
		}
		copy(old[lo:hi], row[lo:hi])
	}
	return nil
}
