package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTokyo(t *testing.T) {
	z := os.Getenv("TOKYO_ZIP")
	if z == "" {
		t.Skip("set TOKYO_ZIP to test the actual Tokyo feed")
	}
	path := filepath.Join(t.TempDir(), "test.db")
	if err := buildDB(z, path); err != nil {
		t.Fatal(err)
	}
	r, err := openRail(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.db.Close()
	t.Log(len(r.Stations), len(r.Trains))
	var day time.Time
	for d := range r.Days {
		if d == "Weekday" {
			day, _ = time.ParseInLocation(dateFormat, r.Days[d].Start, jst)
			for !r.Days[d].active(day) {
				day = day.AddDate(0, 0, 1)
			}
		}
	}
	if day.IsZero() {
		t.Fatal("missing weekday")
	}
	for _, c := range []Config{defaults(), {From: defaultTo, To: defaultFrom, Walk: 5, Transfer: 5}, {From: "Tokyo", To: "Yokohama", Walk: 5, Transfer: 5}} {
		now := day.Add(8*time.Hour + 26*time.Minute + 12*time.Second)
		js, e := r.journeys(c, now, nil)
		if e != nil || len(js) != 2 {
			t.Fatalf("%s to %s: %v %v", c.From, c.To, js, e)
		}
		for _, j := range js {
			t.Log(j)
			if j.Leave.Before(now) || j.Legs[len(j.Legs)-1].To != c.To {
				t.Fatal(j)
			}
			for i, leg := range j.Legs {
				if i > 0 && !j.Legs[i-1].Through && leg.Depart.Sub(j.Legs[i-1].Arrive) < 5*time.Minute {
					t.Fatal("short transfer")
				}
			}
		}
	}
}
