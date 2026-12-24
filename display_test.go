package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStationGlyphsAreCrisp(t *testing.T) {
	r := newRenderer()
	for _, ch := range "上野新宿大船品川横浜東京八王子神田秋葉原" {
		mask := r.glyph(ch)
		lit := 0
		for _, v := range mask.Pix {
			switch v {
			case 255:
				lit++
			case 0:
			default:
				t.Fatalf("%c contains partially covered pixels", ch)
			}
		}
		if lit == 0 || lit == len(mask.Pix) {
			t.Fatalf("unreadable glyph %c", ch)
		}
	}
	if w := r.kanji(0, 0, 48, white, "秋葉原"); w != 48 {
		t.Fatalf("unexpected station width %d", w)
	}
}

func TestPreviews(t *testing.T) {
	r := newRenderer()
	for _, tc := range []struct {
		name       string
		month      time.Month
		hour, code int
	}{
		{"spring", 4, 8, 1}, {"summer", 7, 13, 61}, {"autumn", 10, 17, 2}, {"winter", 12, 8, 0},
		{"last-train", 12, 23, 71}, {"run", 12, 23, 71},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, tc.month, 14, tc.hour, 26, 12, 0, jst)
			b := demo(now)
			b.Weather.Code = tc.code
			if tc.name == "last-train" || tc.name == "run" {
				b.Trips[1].Last = true
				b.Final = b.Trips[1].Legs[0].Depart
				b.Live.Notices = map[string]string{"JR-East.Yamanote": "Delay"}
			}
			if tc.name == "run" {
				now = b.Final.Add(-2 * time.Minute)
			}
			img := r.render(b, now, 0)
			path := filepath.Join("docs", tc.name+".png")
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if e := os.WriteFile(path, encodePNG(img), 0644); e != nil {
					t.Fatal(e)
				}
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			expected, e := png.Decode(f)
			if e != nil {
				t.Fatal(e)
			}
			if expected.Bounds() != img.Bounds() {
				t.Fatal("wrong bounds")
			}
			for y := 0; y < 320; y++ {
				for x := 0; x < 480; x++ {
					if expected.At(x, y) != img.At(x, y) {
						t.Fatalf("different pixel %d,%d", x, y)
					}
				}
			}
			before := bytes.Clone(img.Pix)
			if bytes.Equal(before, r.render(b, now, 4).Pix) {
				t.Error("static animation")
			}
		})
	}
}
func BenchmarkRender(b *testing.B) {
	r := newRenderer()
	now := time.Now().In(jst)
	board := demo(now)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.render(board, now, i)
	}
}
