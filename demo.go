package main

import "time"

// Demo is deterministic and never used as a fallback in live mode.
func demo(now time.Time) Board {
	cfg := defaults()
	r := &Rail{Stations: map[string]Station{}, Lines: map[string]Line{}}
	for id, name := range map[string]string{"Ueno": "上野", "Shinjuku": "新宿", "Kanda": "神田"} {
		r.Stations[id] = Station{ID: id, Name: name, English: id}
	}
	for _, l := range []Line{
		{"JR-East.KeihinTohokuNegishi", "JK", "00BEEB", "Keihin-Tohoku"},
		{"JR-East.Yamanote", "JY", "80C747", "Yamanote"},
		{"JR-East.ChuoRapid", "JC", "FF5C1E", "Chuo Rapid"},
	} {
		r.Lines[l.ID] = l
	}
	var js []Journey
	for i, train := range []Train{
		{ID: "demo-jk", Line: "JR-East.KeihinTohokuNegishi", Head: "大船"},
		{ID: "demo-jy", Line: "JR-East.Yamanote", Head: "東京・品川方面"},
	} {
		dep := now.Truncate(time.Minute).Add(time.Duration(6+i*3) * time.Minute)
		js = append(js, Journey{Leave: dep.Add(-time.Duration(cfg.Walk) * time.Minute), Legs: []Leg{
			{From: cfg.From, To: "Kanda", Train: train, Depart: dep, Arrive: dep.Add(6 * time.Minute)},
			{From: "Kanda", To: cfg.To, Train: Train{Line: "JR-East.ChuoRapid", Head: "高尾"}, Depart: dep.Add(12 * time.Minute), Arrive: dep.Add(24 * time.Minute)},
		}})
	}
	lines := r.watched(cfg, js)
	live := Live{Trips: now, Alerts: now, Notices: map[string]string{}, Worst: map[string]int{}}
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
