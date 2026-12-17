package main

import (
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
)

// Demo is deterministic and never used as a fallback in live mode.
func demo(now time.Time) Board {
	cfg := defaults()
	r := &rail.Rail{Stations: map[string]rail.Station{}, Lines: map[string]rail.Line{}}
	for id, name := range map[string]string{"Ueno": "上野", "Shinjuku": "新宿", "Kanda": "神田"} {
		r.Stations[id] = rail.Station{ID: id, Name: name, English: id}
	}
	for _, l := range []rail.Line{
		{ID: "JR-East.KeihinTohokuNegishi", Code: "JK", Color: "00BEEB", Name: "Keihin-Tohoku"},
		{ID: "JR-East.Yamanote", Code: "JY", Color: "80C747", Name: "Yamanote"},
		{ID: "JR-East.ChuoRapid", Code: "JC", Color: "FF5C1E", Name: "Chuo Rapid"},
	} {
		r.Lines[l.ID] = l
	}
	var js []rail.Journey
	for i, train := range []rail.Train{
		{ID: "demo-jk", Line: "JR-East.KeihinTohokuNegishi", Head: "大船"},
		{ID: "demo-jy", Line: "JR-East.Yamanote", Head: "東京・品川方面"},
	} {
		dep := now.Truncate(time.Minute).Add(time.Duration(6+i*3) * time.Minute)
		js = append(js, rail.Journey{Leave: dep.Add(-time.Duration(cfg.Walk) * time.Minute), Legs: []rail.Leg{
			{From: cfg.From, To: "Kanda", Train: train, Depart: dep, Arrive: dep.Add(6 * time.Minute)},
			{From: "Kanda", To: cfg.To, Train: rail.Train{Line: "JR-East.ChuoRapid", Head: "高尾"}, Depart: dep.Add(12 * time.Minute), Arrive: dep.Add(24 * time.Minute)},
		}})
	}
	lines := r.Watched(cfg.routing(), js)
	live := rail.Live{Trips: now, Alerts: now, Notices: map[string]string{}, Worst: map[string]int{}}
	for _, l := range lines {
		live.Worst[l.ID] = 0
	}
	live.Worst["JR-East.ChuoRapid"] = 5
	w := Weather{At: now, Station: cfg.From, Temp: 8, Night: now.Hour() < 6 || now.Hour() >= 18}
	for i, h := range []int{1, 4, 8} {
		w.Hours = append(w.Hours, Hour{now.Truncate(time.Hour).Add(time.Duration(h) * time.Hour), []int{9, 13, 10}[i], []int{2, 0, 61}[i], []int{20, 0, 75}[i]})
	}
	return Board{Config: cfg, Rail: r, Trips: js, Lines: lines, Weather: w, Live: live}
}
