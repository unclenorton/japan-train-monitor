package rail

import (
	"testing"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"google.golang.org/protobuf/proto"
)

func TestThroughAndTransfer(t *testing.T) {
	r := Rail{Trains: []Train{{ID: "a", Next: "b"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}}
	edges := []Edge{{900, 1000, "B", "C", 3}, {620, 800, "B", "C", 1}, {610, 700, "B", "C", 2}, {500, 600, "A", "B", 0}}
	c := Config{From: "A", To: "C", Transfer: 5}
	js := r.scan(edges, c, time.Now(), nil)
	if len(js) != 1 || !js[0].Legs[0].Through || js[0].Legs[1].Train.ID != "b" {
		t.Fatal(js)
	}
	js = r.scan(edges, c, time.Now(), map[string]bool{"b": true})
	if len(js) != 1 || js[0].Legs[0].Through || js[0].Legs[1].Train.ID != "d" {
		t.Fatal(js)
	}
}

func TestNextDepartures(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, JST)
	var schedule []Journey
	for _, minutes := range []int{-1, 0, 1, 2, 5, 9} {
		depart := now.Add(time.Duration(minutes) * time.Minute)
		schedule = append(schedule, Journey{Legs: []Leg{{Depart: depart}}, Last: minutes == 9})
	}
	for _, tc := range []struct{ walk, second int }{{0, 2}, {5, 5}, {6, 9}, {10, 9}} {
		got := NextDepartures(schedule, now.Add(time.Millisecond), tc.walk)
		if len(got) != 2 || !got[0].Legs[0].Depart.Equal(now.Add(time.Minute)) ||
			!got[1].Legs[0].Depart.Equal(now.Add(time.Duration(tc.second)*time.Minute)) {
			t.Errorf("walk %d: %v", tc.walk, got)
		}
	}
}

func TestCalendar(t *testing.T) {
	d := time.Date(2026, 12, 14, 0, 0, 0, 0, JST)
	c := Calendar{"20261201", "20261231", "1111100", map[string]bool{"20261214": false, "20261213": true}}
	if c.Active(d) || !c.Active(d.AddDate(0, 0, -1)) || !c.Active(d.AddDate(0, 0, 1)) || c.Active(d.AddDate(0, 0, -2)) || c.Active(d.AddDate(0, 1, 0)) {
		t.Fatal("calendar")
	}
	if v, e := seconds("25:20:00"); e != nil || v != 91200 {
		t.Fatal(v, e)
	}
}

func TestLive(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 0, 0, 0, JST)
	f := gtfs.FeedMessage{Header: &gtfs.FeedHeader{GtfsRealtimeVersion: proto.String("2.0"), Timestamp: proto.Uint64(uint64(now.Unix()))}}
	for _, id := range []string{"JR-East.Yamanote.test", "JR-East.Yamanote.cancel", "JR-East.Tokaido.stale"} {
		u := &gtfs.TripUpdate{Trip: &gtfs.TripDescriptor{TripId: proto.String(id)}, Delay: proto.Int32(123)}
		if id == "JR-East.Yamanote.cancel" {
			u.Trip.ScheduleRelationship = gtfs.TripDescriptor_CANCELED.Enum()
		}
		if id == "JR-East.Tokaido.stale" {
			u.Timestamp = proto.Uint64(uint64(now.Unix() - 100))
		}
		f.Entity = append(f.Entity, &gtfs.FeedEntity{Id: proto.String(id), TripUpdate: u})
	}
	b, e := proto.Marshal(&f)
	if e != nil {
		t.Fatal(e)
	}
	var l Live
	if e = l.Parse(b, false, now); e != nil {
		t.Fatal(e)
	}
	if l.Worst["JR-East.Yamanote"] != 3 || len(l.Worst) != 1 || !l.Cancel["JR-East.Yamanote.cancel"] || l.Current(now.Add(91*time.Second)).Cancel != nil {
		t.Fatal(l)
	}
	f.Entity = []*gtfs.FeedEntity{{Id: proto.String("alert"), Alert: &gtfs.Alert{InformedEntity: []*gtfs.EntitySelector{{RouteId: proto.String("JR-East.Yamanote")}}, Effect: gtfs.Alert_NO_SERVICE.Enum()}}}
	b, e = proto.Marshal(&f)
	if e != nil {
		t.Fatal(e)
	}
	if e = l.Parse(b, true, now); e != nil || l.Notices["JR-East.Yamanote"] != "NO_SERVICE" || l.Current(now.Add(11*time.Minute)).Notices != nil {
		t.Fatal(l, e)
	}
}
