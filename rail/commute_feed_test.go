package rail

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommuteFeed(t *testing.T) {
	zip := os.Getenv("TOKYO_ZIP")
	if zip == "" {
		t.Skip("set TOKYO_ZIP to test the actual Tokyo feed")
	}
	path := filepath.Join(t.TempDir(), "compact")
	if err := BuildCompact(zip, path); err != nil {
		t.Fatal(err)
	}
	r, err := OpenCompact(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	day, err := time.ParseInLocation(dateFormat, r.Days["Weekday"].Start, JST)
	if err != nil {
		t.Fatal(err)
	}
	for !r.Days["Weekday"].Active(day) {
		if day.Format(dateFormat) > r.Days["Weekday"].End {
			t.Fatal("no active weekday in timetable")
		}
		day = day.AddDate(0, 0, 1)
	}
	for _, pair := range [][2]string{
		{"Ueno", "Shinjuku"}, {"Shinjuku", "Ueno"}, {"Tokyo", "Yokohama"}, {"Yokohama", "Yotsuya"},
		{"Shinagawa", "Shibuya"}, {"Shibuya", "Shinagawa"}, {"Akihabara", "Ueno"},
	} {
		now := day.Add(8*time.Hour + 26*time.Minute + 12*time.Second)
		routes, err := r.Routes(Config{From: pair[0], To: pair[1], Transfer: 5, Walk: 5}, now)
		if err != nil || len(routes) == 0 {
			t.Fatalf("%v no route: %v", pair, err)
		}
		for _, route := range routes {
			board, err := r.Schedule(route, day, 5, nil)
			if err != nil || len(board[pair[0]]) == 0 || len(board) != len(route.Stops())-1 {
				t.Fatalf("route %v missing timetable: %v", route, err)
			}
			for origin, journeys := range board {
				for i, j := range journeys {
					if j.Legs[0].From != origin || j.Legs[len(j.Legs)-1].To != pair[1] {
						t.Fatalf("wrong endpoints for %v: %v", route, j)
					}
					if i > 0 && j.Leave.Before(journeys[i-1].Leave) ||
						j.Last != j.Leave.Equal(journeys[len(journeys)-1].Leave) {
						t.Fatalf("departure order or last train for %v: %v", route, j)
					}
				}
			}
		}
	}
}
