package rail

import (
	"errors"
	"slices"
	"sort"
	"time"
)

// Segment follows one line between two required stops. Stops includes both
// endpoints and intermediate local stops, even if a particular train skips them.
type Segment struct {
	Line  string
	Stops []string
}

// Route is one direction of a saved commute. A segment boundary is the only
// place a change of train is permitted, apart from explicit in-seat links.
type Route struct {
	Segments []Segment
}

// Stops returns the ordered parent station IDs, including the destination.
func (route Route) Stops() []string {
	var stops []string
	for _, s := range route.Segments {
		if len(s.Stops) == 0 {
			continue
		}
		if len(stops) == 0 {
			stops = append(stops, s.Stops[0])
		}
		stops = append(stops, s.Stops[1:]...)
	}
	return stops
}

// Routes suggests up to five distinct one-way itineraries in order of arrival.
// Discover the return journey separately, as service can be asymmetric.
func (r *Rail) Routes(c Config, now time.Time) ([]Route, error) {
	if err := c.Validate(r); err != nil {
		return nil, err
	}
	start := now.In(JST).Add(time.Duration(c.Walk) * time.Minute)
	if start.Nanosecond() != 0 {
		start = start.Truncate(time.Second).Add(time.Second)
	}
	d := start.Add(-3 * time.Hour)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, JST)
	var candidates []Journey
	for i := 0; i < 2 && len(candidates) == 0; i++ {
		lo := max(0, int(start.Sub(day)/time.Second))
		edges, err := r.connections(day, lo, 27*3600)
		if err != nil {
			return nil, err
		}
		candidates = r.scan(edges, c, day, nil)
		day = day.AddDate(0, 0, 1)
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	// Apply the same detour rule as the departures board before selecting
	// distinct paths. A rare express should not suggest a long backtrack.
	candidates = rankJourneys(candidates, len(candidates))
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if Arrival(a).Equal(Arrival(b)) {
			return len(a.Legs) < len(b.Legs)
		}
		return Arrival(a).Before(Arrival(b))
	})
	patterns, err := r.stopPatterns(candidates)
	if err != nil {
		return nil, err
	}
	var routes []Route
	for _, j := range candidates {
		route := patterns.route(j)
		if _, err := r.indexRoute(route); err != nil {
			continue // Loops and backtracking are not unambiguous saved commutes.
		}
		if !slices.ContainsFunc(routes, func(other Route) bool {
			return slices.EqualFunc(route.Segments, other.Segments, func(a, b Segment) bool {
				return a.Line == b.Line && slices.Equal(a.Stops, b.Stops)
			})
		}) {
			routes = append(routes, route)
			if len(routes) == 5 {
				break
			}
		}
	}
	return routes, nil
}

type stopPatterns struct {
	byTrain map[string][]string
	byLine  map[string][][]string
}

// Look across service calendars because a rapid may skip a stop which has
// local service only on weekdays. Do this during setup, never on widget reads.
func (r *Rail) stopPatterns(candidates []Journey) (stopPatterns, error) {
	wanted := map[string]bool{}
	for _, j := range candidates {
		for _, l := range j.Legs {
			wanted[l.Train.Line] = true
		}
	}
	runs := make([][]string, len(r.Trains))
	for service := range r.Days {
		edges, err := r.Store.Connections(service, 0, 27*3600)
		if err != nil {
			return stopPatterns{}, err
		}
		for _, e := range slices.Backward(edges) {
			if !wanted[r.Trains[e.N].Line] {
				continue
			}
			if len(runs[e.N]) == 0 {
				runs[e.N] = append(runs[e.N], e.Src)
			}
			runs[e.N] = append(runs[e.N], e.Dst)
		}
	}
	p := stopPatterns{map[string][]string{}, map[string][][]string{}}
	for n, stops := range runs {
		if len(stops) == 0 {
			continue
		}
		t := r.Trains[n]
		p.byTrain[t.ID] = stops
		if !slices.ContainsFunc(p.byLine[t.Line], func(other []string) bool { return slices.Equal(stops, other) }) {
			p.byLine[t.Line] = append(p.byLine[t.Line], stops)
		}
	}
	return p, nil
}

func section(run []string, from, to string) []string {
	i := slices.Index(run, from)
	if i == -1 {
		return nil
	}
	j := slices.Index(run[i+1:], to)
	if j == -1 {
		return nil
	}
	return run[i : i+2+j]
}

func (p stopPatterns) route(j Journey) Route {
	var route Route
	for i, leg := range j.Legs {
		run := p.byTrain[leg.Train.ID]
		stops := section(run, leg.From, leg.To)
		if len(stops) < 2 {
			return Route{}
		}
		expanded := []string{leg.From}
		for k, to := range stops[1:] {
			best := stops[k : k+2]
			for _, local := range p.byLine[leg.Train.Line] {
				alt := section(local, stops[k], to)
				// Do not go around the opposite side of a loop to add
				// "local" stops that are already on the selected train.
				if len(alt) > len(best) && !slices.ContainsFunc(alt[1:len(alt)-1], func(s string) bool {
					return slices.Contains(run, s)
				}) {
					best = alt
				}
			}
			expanded = append(expanded, best[1:]...)
		}
		// A through train can change trip ID without changing line.
		if i > 0 && j.Legs[i-1].Through && leg.Train.Line == j.Legs[i-1].Train.Line {
			last := &route.Segments[len(route.Segments)-1]
			last.Stops = append(last.Stops, expanded[1:]...)
		} else {
			route.Segments = append(route.Segments, Segment{leg.Train.Line, expanded})
		}
	}
	return route
}

type routeStop struct {
	line       string
	index, end int
	transfer   bool
}
type routeIndex map[string]routeStop

func (r *Rail) indexRoute(route Route) (routeIndex, error) {
	index := routeIndex{}
	var last string
	for i, seg := range route.Segments {
		if len(seg.Stops) < 2 || r.Lines[seg.Line].ID == "" || i > 0 && seg.Stops[0] != last {
			return nil, errors.New("invalid or disconnected route segment")
		}
		end := len(index) + len(seg.Stops) - 1
		for n, s := range seg.Stops[:len(seg.Stops)-1] {
			if _, exists := index[s]; exists || r.Stations[s].ID == "" {
				return nil, errors.New("unknown or repeated route station")
			}
			index[s] = routeStop{seg.Line, len(index), end, i > 0 && n == 0}
		}
		last = seg.Stops[len(seg.Stops)-1]
	}
	if _, exists := index[last]; exists || r.Stations[last].ID == "" {
		return nil, errors.New("invalid route destination")
	}
	index[last] = routeStop{index: len(index)}
	return index, nil
}

// Allow forward jumps over local stops, but never over a required transfer.
func (idx routeIndex) allows(e Edge, line string) bool {
	src, dst := idx[e.Src], idx[e.Dst]
	return src.line == line && src.index < dst.index && dst.index <= src.end
}

// Schedule computes every eligible origin in one reverse scan. The day is a
// JST service date, including departures up to 27:00. Leave equals departure
// so the caller can apply the current walk without recomputing the timetable.
func (r *Rail) Schedule(route Route, day time.Time, transfer int, cancel map[string]bool) (map[string][]Journey, error) {
	if transfer < 1 || transfer > 30 {
		return nil, errors.New("check transfer time")
	}
	index, err := r.indexRoute(route)
	if err != nil {
		return nil, err
	}
	d := day.In(JST)
	day = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, JST)
	edges, err := r.connections(day, 0, 27*3600)
	if err != nil {
		return nil, err
	}
	stops := route.Stops()
	board := make(map[string][]Journey, len(stops)-1)
	for _, s := range stops[:len(stops)-1] {
		board[s] = []Journey{}
	}
	c := Config{To: stops[len(stops)-1], Transfer: transfer}
	r.scanRoutes(edges, c, day, cancel, index, func(j Journey) {
		from := j.Legs[0].From
		board[from] = append(board[from], j)
	})
	for s, js := range board {
		if len(js) == 0 {
			continue
		}
		for i := range js {
			js[i].Last = js[i].Leave.Equal(js[0].Leave)
		}
		board[s] = rankJourneys(js, len(js))
	}
	return board, nil
}
