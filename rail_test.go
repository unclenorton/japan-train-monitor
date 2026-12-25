package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
	"github.com/unclenorton/japan-train-monitor/rail/railsql"
)

func TestTokyo(t *testing.T) {
	z := os.Getenv("TOKYO_ZIP")
	if z == "" {
		t.Skip("set TOKYO_ZIP to test the actual Tokyo feed")
	}
	path := filepath.Join(t.TempDir(), "test.db")
	if err := railsql.Build(z, path); err != nil {
		t.Fatal(err)
	}
	r, err := railsql.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	compact := filepath.Join(t.TempDir(), "compact")
	if err := rail.BuildCompact(z, compact); err != nil {
		t.Fatal(err)
	}
	m, err := rail.OpenCompact(compact)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for service := range r.Days {
		db, err := r.Connections(service, 0, 27*3600)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := m.Connections(service, 0, 27*3600)
		if err != nil || !slices.Equal(db, mem) {
			t.Fatalf("%s: compact store differs from SQLite: %v", service, err)
		}
	}
	t.Log(len(r.Stations), len(r.Trains))
	var day time.Time
	for d := range r.Days {
		if d == "Weekday" {
			day, _ = time.ParseInLocation(dateFormat, r.Days[d].Start, jst)
			for !r.Days[d].Active(day) {
				day = day.AddDate(0, 0, 1)
			}
		}
	}
	if day.IsZero() {
		t.Fatal("missing weekday")
	}
	for _, c := range []Config{defaults(), {From: defaultTo, To: defaultFrom, Walk: 5, Transfer: 5}, {From: "Tokyo", To: "Yokohama", Walk: 5, Transfer: 5}} {
		now := day.Add(8*time.Hour + 26*time.Minute + 12*time.Second)
		js, e := r.Journeys(c.routing(), now, nil)
		if e != nil || len(js) != 2 {
			t.Fatalf("%s to %s: %v %v", c.From, c.To, js, e)
		}
		mobile, err := m.Journeys(c.routing(), now, nil)
		if err != nil || !reflect.DeepEqual(js, mobile) {
			t.Fatalf("mobile journey mismatch %v: %v", mobile, err)
		}
		for _, j := range js {
			t.Log(j)
			if !j.Legs[0].Depart.After(now) || j.Legs[len(j.Legs)-1].To != c.To {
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
