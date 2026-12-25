package rail

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// Config describes a journey request. Walk and Transfer are whole minutes.
type Config struct {
	From, To       string
	Walk, Transfer int
	Extra          []string
}

// ErrMargins distinguishes an invalid walk or connection margin from a bad station.
var ErrMargins = errors.New("check walking and transfer times")

func (c Config) Validate(r *Rail) error {
	if c.From == c.To || r.Stations[c.From].ID == "" || r.Stations[c.To].ID == "" {
		return errors.New("choose two different stations")
	}
	if c.Walk < 0 || c.Walk > 120 || c.Transfer < 1 || c.Transfer > 30 {
		return ErrMargins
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

func (j Journey) Highlight(now time.Time) bool {
	return j.Last && len(j.Legs) > 0 && now.Before(j.Legs[0].Depart) && j.Legs[0].Depart.Sub(now) <= 30*time.Minute
}

// Edge links two consecutive stops. Times are seconds from service midnight.
type Edge struct {
	Dep, Arr int
	Src, Dst string
	N        int // index in Rail.Trains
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

func (r *Rail) scan(edges []Edge, c Config, day time.Time, cancel map[string]bool) []Journey {
	var results []Journey
	r.scanRoutes(edges, c, day, cancel, nil, func(j Journey) {
		results = append(results, j)
	})
	return results
}

// Scan connections backwards. At each transfer station store only departures
// improving arrival time or changes over all later departures. A saved route
// emits journeys for every origin in one pass, the Pi only needs c.From.
func (r *Rail) scanRoutes(edges []Edge, c Config, day time.Time, cancel map[string]bool, route routeIndex, emit func(Journey)) {
	byStop := map[string][]*path{}
	onBoard := map[string]*path{}
	for _, e := range edges {
		t := r.Trains[e.N]
		if cancel[t.ID] {
			continue
		}
		if route != nil && !route.allows(e, t.Line) {
			delete(onBoard, t.ID)
			continue
		}
		p := path{dep: e.Dep, src: e.Src, dst: e.Dst, arr: e.Arr, finish: e.Arr, train: t}
		if e.Dst != c.To {
			var best *path
			if q := onBoard[t.ID]; q != nil && q.src == e.Dst && q.dep >= e.Arr {
				p.dst, p.arr, p.finish, p.changes, p.through, p.next = q.dst, q.arr, q.finish, q.changes, q.through, q.next
				best = &p
			} else if q := onBoard[t.Next]; q != nil && q.src == e.Dst && q.dep >= e.Arr {
				p.finish, p.changes, p.through, p.next = q.finish, q.changes, true, q
				best = &p
			}
			list := byStop[e.Dst]
			i := sort.Search(len(list), func(i int) bool { return list[i].dep < e.Arr+c.Transfer*60 })
			if i > 0 {
				q := list[i-1]
				alt := path{e.Dep, e.Arr, q.finish, q.changes + 1, e.Src, e.Dst, t, false, q}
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
		if (route != nil || e.Src == c.From) && p.changes <= 4 {
			at := func(s int) time.Time { return day.Add(time.Duration(s) * time.Second) }
			j := Journey{Leave: at(e.Dep - c.Walk*60)}
			for q := &p; q != nil; q = q.next {
				j.Legs = append(j.Legs, Leg{q.src, q.dst, q.train, at(q.dep), at(q.arr), q.through})
			}
			emit(j)
		}
		if e.Src == c.From {
			// Never recommend boarding in the wrong direction and doubling back.
			delete(onBoard, t.ID)
			continue
		}
		onBoard[t.ID] = &p
		if route != nil && !route[e.Src].transfer {
			continue
		}
		list := byStop[e.Src]
		if len(list) == 0 || p.better(list[len(list)-1]) {
			byStop[e.Src] = append(list, &p)
		}
	}
}

func (r *Rail) Journeys(c Config, now time.Time, cancel map[string]bool) ([]Journey, error) {
	// The walk affects the countdown, but never hides the next departure.
	now = now.In(JST).Truncate(time.Second)
	start := now.Add(time.Second)
	midnight := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, JST)
	var all []Journey
	for offset := -1; offset <= 1; offset++ {
		day := midnight.AddDate(0, 0, offset)
		lo := max(0, int(start.Sub(day)/time.Second))
		if lo >= 27*3600 {
			continue
		}
		if offset >= 0 && len(all) >= 2 && !all[0].Leave.Before(now) {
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
			if day.Format(dateFormat) == ServiceDate(now) {
				blocked = cancel
			}
			js := r.scan(edges, c, day, blocked)
			if hi == 27*3600 && len(js) > 0 {
				for k := range js {
					js[k].Last = js[k].Leave.Equal(js[0].Leave)
				}
			}
			if hi == 27*3600 || len(js) >= 3 && !js[0].Leave.Before(now) {
				all = append(all, js...)
				break
			}
		}
	}
	return NextDepartures(rankJourneys(all, len(all)), now, c.Walk), nil
}

// NextDepartures takes a ranked schedule in departure order. Keep the imminent
// train and reserve the second row for a walkable option or the final service.
// Use departure times because cached schedules have no walk applied to Leave.
func NextDepartures(schedule []Journey, now time.Time, walk int) []Journey {
	now = now.Truncate(time.Second)
	start := sort.Search(len(schedule), func(i int) bool {
		return schedule[i].Legs[0].Depart.After(now)
	})
	upcoming := schedule[start:]
	if len(upcoming) < 2 {
		return upcoming
	}
	cutoff := now.Add(time.Duration(walk) * time.Minute)
	for _, j := range upcoming[1:] {
		if j.Last || !j.Legs[0].Depart.Before(cutoff) {
			return []Journey{upcoming[0], j}
		}
	}
	return upcoming[:1]
}

func rankJourneys(all []Journey, limit int) []Journey {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Leave.Equal(all[j].Leave) {
			return Arrival(all[i]).Before(Arrival(all[j]))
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
			if Arrival(j).Sub(Arrival(other)) > 15*time.Minute {
				good = false
				break
			}
		}
		if good {
			out = append(out, j)
		}
		if len(out) == limit {
			break
		}
	}
	return out
}

func Arrival(j Journey) time.Time { return j.Legs[len(j.Legs)-1].Arrive }

func ServiceDate(t time.Time) string { return t.In(JST).Add(-3 * time.Hour).Format(dateFormat) }

func (r *Rail) Watched(c Config, js []Journey) []Line {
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

func (r *Rail) connections(day time.Time, lo, hi int) ([]Edge, error) {
	var edges []Edge
	merged := false
	for id, cal := range r.Days {
		if !cal.Active(day) {
			continue
		}
		batch, err := r.Connections(id, lo, hi)
		if err != nil {
			return nil, err
		}
		if len(edges) == 0 {
			// The store may share an immutable sorted slice. An append
			// for a second active service must allocate a separate buffer.
			edges = batch[:len(batch):len(batch)]
		} else if len(batch) > 0 {
			edges = append(edges, batch...)
			merged = true
		}
	}
	if merged {
		sort.SliceStable(edges, func(i, j int) bool { return edges[i].Dep > edges[j].Dep })
	}
	return edges, nil
}

// The end-of-service notice must survive both the two-row limit and the
// walking cutoff. Search the service day independently of today's first train.
func (r *Rail) LastDeparture(c Config, now time.Time, cancel map[string]bool) (time.Time, error) {
	d := now.In(JST).Add(-3 * time.Hour)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, JST)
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
