package main

import (
	"errors"
	"sort"
	"strings"
	"time"
)

type Config struct {
	From, To       string
	Walk, Transfer int
	Extra          []string
	Brightness     int
	Dim, Animate   bool
}

func defaults() Config { return Config{defaultFrom, defaultTo, 5, 5, nil, 100, true, true} }
func (c Config) validate(r *Rail) error {
	if c.From == c.To || r.Stations[c.From].ID == "" || r.Stations[c.To].ID == "" {
		return errors.New("choose two different stations")
	}
	if c.Walk < 0 || c.Walk > 120 || c.Transfer < 1 || c.Transfer > 30 || c.Brightness < 5 || c.Brightness > 100 {
		return errors.New("check walking time, transfer time and brightness")
	}
	for _, id := range c.Extra {
		if r.Lines[id].ID == "" {
			return errors.New("unknown line")
		}
	}
	return nil
}

type Leg struct {
	From, To       string
	Train          Train
	Depart, Arrive time.Time
	Through        bool
}
type Journey struct {
	Legs  []Leg
	Leave time.Time
	Last  bool
}

func (j Journey) highlight(now time.Time) bool {
	return j.Last && len(j.Legs) > 0 && !now.After(j.Leave) && j.Legs[0].Depart.Sub(now) <= 30*time.Minute
}

type edge struct {
	dep, arr int
	src, dst string
	n        int
}
type path struct {
	dep, arr, finish, changes int
	src, dst                  string
	train                     Train
	through                   bool
	next                      *path
}

func (p *path) better(q *path) bool {
	return p != nil && (q == nil || p.finish < q.finish || p.finish == q.finish && p.changes < q.changes)
}

// Scan connections backwards. For each station store only departures that
// improve arrival time or the number of changes over all later departures.
func (r *Rail) scan(edges []edge, c Config, day time.Time, cancel map[string]bool) []Journey {
	byStop := map[string][]*path{}
	onBoard := map[string]*path{}
	var results []Journey
	for _, e := range edges {
		t := r.Trains[e.n]
		if cancel[t.ID] {
			continue
		}
		p := path{dep: e.dep, src: e.src, dst: e.dst, arr: e.arr, finish: e.arr, train: t}
		if e.dst != c.To {
			var best *path
			if q := onBoard[t.ID]; q != nil && q.src == e.dst && q.dep >= e.arr {
				p.dst, p.arr, p.finish, p.changes, p.through, p.next = q.dst, q.arr, q.finish, q.changes, q.through, q.next
				best = &p
			} else if q := onBoard[t.Next]; q != nil && q.src == e.dst && q.dep >= e.arr {
				p.finish, p.changes, p.through, p.next = q.finish, q.changes, true, q
				best = &p
			}
			list := byStop[e.dst]
			i := sort.Search(len(list), func(i int) bool { return list[i].dep < e.arr+c.Transfer*60 })
			if i > 0 {
				q := list[i-1]
				alt := path{e.dep, e.arr, q.finish, q.changes + 1, e.src, e.dst, t, false, q}
				if alt.better(best) {
					p = alt
					best = &p
				}
			}
			if best == nil {
				delete(onBoard, t.ID)
				continue
			}
		}
		if e.src == c.From {
			// Never recommend boarding in the wrong direction and doubling back.
			delete(onBoard, t.ID)
			if p.changes > 4 {
				continue
			}
			at := func(s int) time.Time { return day.Add(time.Duration(s) * time.Second) }
			j := Journey{Leave: at(e.dep - c.Walk*60)}
			for q := &p; q != nil; q = q.next {
				j.Legs = append(j.Legs, Leg{q.src, q.dst, q.train, at(q.dep), at(q.arr), q.through})
			}
			results = append(results, j)
			continue
		}
		onBoard[t.ID] = &p
		list := byStop[e.src]
		if len(list) == 0 || p.better(list[len(list)-1]) {
			byStop[e.src] = append(list, &p)
		}
	}
	return results
}

func (r *Rail) journeys(c Config, now time.Time, cancel map[string]bool) ([]Journey, error) {
	start := now.In(jst).Add(time.Duration(c.Walk) * time.Minute)
	if start.Nanosecond() != 0 {
		start = start.Truncate(time.Second).Add(time.Second)
	}
	midnight := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, jst)
	var all []Journey
	for offset := -1; offset <= 1; offset++ {
		day := midnight.AddDate(0, 0, offset)
		lo := max(0, int(start.Sub(day)/time.Second))
		if lo >= 27*3600 {
			continue
		}
		if offset >= 0 && len(all) >= 2 {
			break
		}
		// A pre-dawn query must include at least the first morning services.

		for _, span := range []int{3, 9, 27} {
			hi := min(27*3600, max(7*3600, lo+span*3600))
			// Finish the late service day before identifying its final connection.
			if lo >= 20*3600 {
				hi = 27 * 3600
			}
			edges, err := r.connections(day, lo, hi)
			if err != nil {
				return nil, err
			}
			var blocked map[string]bool
			if day.Format(dateFormat) == serviceDate(now) {
				blocked = cancel
			}
			js := r.scan(edges, c, day, blocked)
			if hi == 27*3600 && len(js) > 0 {
				for k := range js {
					js[k].Last = js[k].Leave.Equal(js[0].Leave)
				}
			}
			if len(js) >= 3 || hi == 27*3600 {
				all = append(all, js...)
				break
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Leave.Equal(all[j].Leave) {
			return arrival(all[i]).Before(arrival(all[j]))
		}
		return all[i].Leave.Before(all[j].Leave)
	})
	// Drop long detours overtaken by a much better option a few minutes later.
	var out []Journey
	for i, j := range all {
		good := true
		for _, other := range all[i+1:] {
			if other.Leave.Sub(j.Leave) > 15*time.Minute {
				break
			}
			if arrival(j).Sub(arrival(other)) > 15*time.Minute {
				good = false
				break
			}
		}
		if good {
			out = append(out, j)
		}
		if len(out) == 2 {
			break
		}
	}
	return out, nil
}
func arrival(j Journey) time.Time    { return j.Legs[len(j.Legs)-1].Arrive }
func serviceDate(t time.Time) string { return t.In(jst).Add(-3 * time.Hour).Format(dateFormat) }
func (r *Rail) watched(c Config, js []Journey) []Line {
	ids := append([]string(nil), c.Extra...)
	for _, j := range js {
		for _, leg := range j.Legs {
			ids = append(ids, leg.Train.Line)
			if strings.HasPrefix(leg.Train.Next, "JR-East.Yokohama.") {
				ids = append(ids, "JR-East.Yokohama")
			}
		}
	}
	seen := map[string]bool{}
	var out []Line
	for _, id := range ids {
		if !seen[id] && r.Lines[id].ID != "" {
			out = append(out, r.Lines[id])
			seen[id] = true
		}
	}
	return out
}
func (r *Rail) connections(day time.Time, lo, hi int) ([]edge, error) {
	var edges []edge
	for id, cal := range r.Days {
		if !cal.active(day) {
			continue
		}
		rows, err := r.db.Query("SELECT dep,arr,src,dst,train FROM edge WHERE service=? AND dep>=? AND dep<? ORDER BY dep DESC,rowid DESC", id, lo, hi)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var e edge
			if err = rows.Scan(&e.dep, &e.arr, &e.src, &e.dst, &e.n); err != nil {
				rows.Close()
				return nil, err
			}
			edges = append(edges, e)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].dep > edges[j].dep })

	return edges, nil
}

// The end-of-service notice must survive both the two-row limit and the
// walking cutoff. Search the service day independently of today's first train.
func (r *Rail) lastDeparture(c Config, now time.Time, cancel map[string]bool) (time.Time, error) {
	d := now.In(jst).Add(-3 * time.Hour)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, jst)
	for _, h := range []int{22, 16, 0} {
		edges, e := r.connections(day, h*3600, 27*3600)
		if e != nil {
			return time.Time{}, e
		}
		if js := r.scan(edges, c, day, cancel); len(js) > 0 {
			return js[0].Legs[0].Depart, nil
		}
	}
	return time.Time{}, nil
}
