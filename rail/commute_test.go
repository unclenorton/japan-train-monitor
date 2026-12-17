package rail

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

type commuteStore map[string][]Edge

func (s commuteStore) Connections(service string, lo, hi int) ([]Edge, error) {
	edges := s[service]
	for len(edges) > 0 && edges[0].Dep >= hi {
		edges = edges[1:]
	}
	for len(edges) > 0 && edges[len(edges)-1].Dep < lo {
		edges = edges[:len(edges)-1]
	}
	return edges, nil
}

func (s commuteStore) Close() error { return nil }

func exampleCommute() (*Rail, time.Time, Route) {
	day := time.Date(2026, 12, 14, 0, 0, 0, 0, JST)
	route := Route{[]Segment{{"x", []string{"A", "B", "C"}}, {"y", []string{"C", "D"}}}}
	r := Rail{
		Days: map[string]Calendar{
			"daily":   {Start: "20260101", End: "20270101", Days: "1111111"},
			"weekday": {Start: "20260101", End: "20270101", Days: "1111100"},
		},
		Stations: map[string]Station{"A": {ID: "A"}, "B": {ID: "B"}, "C": {ID: "C"}, "D": {ID: "D"}},
		Lines:    map[string]Line{"x": {ID: "x"}, "y": {ID: "y"}, "z": {ID: "z"}},
		Trains: []Train{
			{ID: "rapid", Line: "x"}, {ID: "local", Line: "x"}, {ID: "change", Line: "y"},
			{ID: "linked", Line: "x", Next: "next"}, {ID: "next", Line: "y"},
			{ID: "other", Line: "z"}, {ID: "return", Line: "z"},
		},
		Store: commuteStore{
			"daily": {
				{87010, 87300, "C", "D", 4},
				{86400, 87000, "A", "C", 3},
				{30000, 30300, "D", "A", 6},
				{29400, 30000, "C", "D", 2},
				{28900, 29000, "A", "D", 5},
				{28800, 29100, "A", "C", 0},
			},
			"weekday": {{28900, 29100, "B", "C", 1}, {28700, 28800, "A", "B", 1}},
		},
	}
	return &r, day, route
}

func TestRoutesIncludeLocalStopsAndReturn(t *testing.T) {
	r, day, want := exampleCommute()
	for _, d := range []time.Time{day, day.AddDate(0, 0, -1)} {
		// Even Sunday's rapid must include weekday-only B in the saved route.
		got, err := r.Routes(Config{From: "A", To: "D", Transfer: 5}, d.Add(7*time.Hour))
		if err != nil || len(got) != 2 || got[0].Segments[0].Line != "z" || !reflect.DeepEqual(got[1], want) {
			t.Fatalf("%v: got %+v, %v", d, got, err)
		}
		if !slices.Equal(got[1].Stops(), []string{"A", "B", "C", "D"}) {
			t.Fatalf("lost or duplicated a station: %v", got[1].Stops())
		}
	}
	got, err := r.Routes(Config{From: "D", To: "A", Transfer: 5}, day.Add(7*time.Hour))
	if err != nil || len(got) != 1 || !slices.Equal(got[0].Stops(), []string{"D", "A"}) {
		t.Fatalf("asymmetric return: %+v, %v", got, err)
	}
}

func TestScheduleEveryOrigin(t *testing.T) {
	r, day, route := exampleCommute()
	// An alternate-line shortcut, skipping C on the right line, doubling
	// back or changing at B must all be excluded before ranking journeys.
	r.Trains = append(r.Trains, Train{ID: "skip", Line: "x"}, Train{ID: "back", Line: "x"}, Train{ID: "short", Line: "x"})
	store := r.Store.(commuteStore)
	store["daily"] = append(store["daily"],
		Edge{28100, 28300, "A", "D", 7},
		Edge{28000, 28100, "B", "A", 8},
		Edge{27000, 28000, "A", "B", 9},
	)
	board, err := r.Schedule(route, day.Add(8*time.Hour), 5, nil)
	if err != nil || len(board) != 3 || len(board["A"]) != 3 || len(board["B"]) != 1 || len(board["C"]) != 2 {
		t.Fatalf("%+v, %v", board, err)
	}
	a, b := board["A"], board["B"]
	if a[0].Legs[0].Train.ID != "local" || a[1].Legs[0].Train.ID != "rapid" || a[1].Last ||
		b[0].Legs[0].Train.ID != "local" || !b[0].Last || !b[0].Leave.Equal(day.Add(28900*time.Second)) {
		t.Fatal("local and rapid", a, b)
	}
	if !a[2].Last || !a[2].Leave.Equal(day.Add(24*time.Hour)) || !a[2].Legs[0].Through || a[2].Legs[1].Train.ID != "next" {
		t.Fatal("last through train", a[2])
	}
	board, err = r.Schedule(route, day, 5, map[string]bool{"next": true})
	if err != nil || len(board["A"]) != 2 || !board["A"][1].Last {
		t.Fatal("cancellation", board, err)
	}
	board, err = r.Schedule(route, day.AddDate(0, 0, -1), 5, nil)
	if _, ok := board["B"]; err != nil || !ok || len(board["B"]) != 0 {
		t.Fatal("Sunday board for skipped station", board, err)
	}
}

func TestRejectStaleAndDisconnectedRoutes(t *testing.T) {
	r, day, _ := exampleCommute()
	for _, route := range []Route{
		{},
		{[]Segment{{"removed", []string{"A", "B"}}}},
		{[]Segment{{"x", []string{"A", "unknown"}}}},
		{[]Segment{{"x", []string{"A", "B", "A"}}}},
		{[]Segment{{"x", []string{"A", "B"}}, {"y", []string{"C", "D"}}}},
	} {
		if _, err := r.Schedule(route, day, 5, nil); err == nil {
			t.Fatalf("accepted %+v", route)
		}
	}
}

func TestLoopRouteDoesNotExpandInReverse(t *testing.T) {
	run := []string{"A", "B", "C", "D", "A"}
	p := stopPatterns{map[string][]string{"t": run}, map[string][][]string{"x": {run, {"B", "A", "D", "C", "B"}}}}
	j := Journey{Legs: []Leg{{From: "A", To: "B", Train: Train{ID: "t", Line: "x"}}}}
	if got := p.route(j).Stops(); !slices.Equal(got, []string{"A", "B"}) {
		t.Fatalf("wrong side of loop: %v", got)
	}
}
