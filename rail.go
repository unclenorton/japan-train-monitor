package main

import (
	"archive/zip"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	_ "modernc.org/sqlite"
	"os"
	"strconv"
	"strings"
	"time"
)

var jst = time.FixedZone("JST", 32400)

const defaultFrom = "Ueno"
const defaultTo = "Shinjuku"
const dateFormat = "20060102"

type Station struct {
	ID, Name, English string
	Lat, Lon          float64
}
type Line struct{ ID, Code, Color, Name string }
type Train struct{ ID, Line, Head, Next string }
type Calendar struct {
	Start, End, Days string
	Exceptions       map[string]bool
}

func (c Calendar) active(t time.Time) bool {
	d := t.Format(dateFormat)
	if v, ok := c.Exceptions[d]; ok {
		return v
	}
	return d >= c.Start && d <= c.End && len(c.Days) == 7 && c.Days[(int(t.Weekday())+6)%7] == '1'
}

type Rail struct {
	db       *sql.DB
	Stations map[string]Station
	Lines    map[string]Line
	Trains   []Train
	Days     map[string]Calendar
}

func openRail(path string) (*Rail, error) {
	if _, e := os.Stat(path); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	r := &Rail{db: db}
	var b []byte
	var n int
	if e = db.QueryRow("SELECT data,(SELECT count(*) FROM edge) FROM catalog").Scan(&b, &n); e == nil {
		e = json.Unmarshal(b, r)
	}
	if e == nil && (n < 10000 || r.Stations[defaultFrom].ID == "" || r.Stations[defaultTo].ID == "" || len(r.Days) == 0) {
		e = errors.New("incomplete Tokyo timetable")
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return r, nil
}

func stream(z *zip.ReadCloser, file, fields string, fn func([]string) error) error {
	f, e := z.Open(file + ".txt")
	if e != nil {
		return e
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.ReuseRecord = true
	header, e := r.Read()
	if e != nil {
		return e
	}
	var indices []int
	for _, name := range strings.Fields(fields) {
		idx := -1
		for i, col := range header {
			if col == name {
				idx = i
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("%s missing %s", file, name)
		}
		indices = append(indices, idx)
	}
	a := make([]string, len(indices))
	for {
		row, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for i, k := range indices {
			a[i] = row[k]
		}
		if err = fn(a); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
}
func seconds(s string) (int, error) {
	a := strings.Split(s, ":")
	if len(a) == 3 {
		h, x := strconv.Atoi(a[0])
		m, y := strconv.Atoi(a[1])
		v, z := strconv.Atoi(a[2])
		if x == nil && y == nil && z == nil && h >= 0 && h < 48 && m >= 0 && m < 60 && v >= 0 && v < 60 {
			return h*3600 + m*60 + v, nil
		}
	}
	return 0, fmt.Errorf("bad time %q", s)
}

// Build in a fresh staging file. Only the compact JR East catalog stays in RAM.
func buildDB(src, path string) error {
	z, e := zip.OpenReader(src)
	if e != nil {
		return e
	}
	defer z.Close()
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return e
	}
	defer db.Close()
	if _, e = db.Exec(`PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF; PRAGMA cache_size=-4096;
 CREATE TABLE catalog(data BLOB);
 CREATE TABLE edge(service,dep INTEGER,arr INTEGER,src,dst,train INTEGER);`); e != nil {
		return e
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	r := Rail{Stations: map[string]Station{}, Lines: map[string]Line{}, Days: map[string]Calendar{}}
	if e = stream(z, "calendar", "service_id start_date end_date monday tuesday wednesday thursday friday saturday sunday", func(a []string) error {
		r.Days[a[0]] = Calendar{a[1], a[2], strings.Join(a[3:], ""), map[string]bool{}}
		return nil
	}); e != nil {
		return e
	}
	if e = stream(z, "calendar_dates", "service_id date exception_type", func(a []string) error {
		if r.Days[a[0]].Exceptions == nil {
			return errors.New("unknown calendar")
		}
		r.Days[a[0]].Exceptions[a[1]] = a[2] == "1"
		return nil
	}); e != nil {
		return e
	}
	if e = stream(z, "routes", "agency_id route_id route_short_name route_long_name route_color", func(a []string) error {
		if a[0] == "JR-East" {
			code := a[2]
			if code == "" {
				code = "JR"
			}
			r.Lines[a[1]] = Line{a[1], code, a[4], a[3]}
		}
		return nil
	}); e != nil {
		return e
	}
	stops := map[string]Station{}
	if e = stream(z, "stops", "stop_id stop_name stop_lat stop_lon parent_station", func(a []string) error {
		if !strings.HasPrefix(a[0], "JR-East.") {
			return nil
		}
		id := a[4]
		if id == "" {
			id = a[0]
		}
		name, en, _ := strings.Cut(a[1], " ")
		lat, err := strconv.ParseFloat(a[2], 64)
		if err != nil {
			return err
		}
		lon, err := strconv.ParseFloat(a[3], 64)
		if err != nil {
			return err
		}
		stops[a[0]] = Station{id, name, en, lat, lon}
		return nil
	}); e != nil {
		return e
	}
	next := map[string]string{}
	if e = stream(z, "transfers", "from_trip_id to_trip_id transfer_type", func(a []string) error {
		if a[2] == "4" && strings.HasPrefix(a[0], "JR-East.") && strings.HasPrefix(a[1], "JR-East.") {
			next[a[0]] = a[1]
		}
		return nil
	}); e != nil {
		return e
	}
	type trip struct {
		n       int
		service string
	}
	trips := map[string]trip{}
	if e = stream(z, "trips", "trip_id route_id service_id trip_headsign", func(a []string) error {
		if r.Lines[a[1]].ID == "" || strings.Contains(a[3], "有料特急") {
			return nil
		}
		trips[a[0]] = trip{len(r.Trains), a[2]}
		head := a[3]
		if _, tail, found := strings.Cut(head, ") "); found {
			head = tail
		}
		head, _, _ = strings.Cut(head, " ")
		r.Trains = append(r.Trains, Train{a[0], a[1], head, next[a[0]]})
		return nil
	}); e != nil {
		return e
	}
	stmt, e := tx.Prepare("INSERT INTO edge VALUES(?,?,?,?,?,?)")
	if e != nil {
		return e
	}
	defer stmt.Close()
	prev := -1
	var srcID string
	var dep, seq int
	if e = stream(z, "stop_times", "trip_id stop_sequence stop_id arrival_time departure_time", func(a []string) error {
		t, ok := trips[a[0]]
		if !ok {
			return nil
		}
		s := stops[a[2]]
		if s.ID == "" {
			return fmt.Errorf("unknown stop %s", a[2])
		}
		r.Stations[s.ID] = s
		arr, err := seconds(a[3])
		if err != nil {
			return err
		}
		leave, err := seconds(a[4])
		if err != nil {
			return err
		}
		index, err := strconv.Atoi(a[1])
		if err != nil {
			return err
		}
		if prev == t.n {
			if index <= seq || arr < dep {
				return fmt.Errorf("unordered stops on %s", a[0])
			}
			if _, err = stmt.Exec(t.service, dep, arr, srcID, s.ID, t.n); err != nil {
				return err
			}
		}
		prev, srcID, dep, seq = t.n, s.ID, leave, index
		return nil
	}); e != nil {
		return e
	}
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO catalog VALUES(?)", b); e != nil {
		return e
	}
	if _, e = tx.Exec("CREATE INDEX departures ON edge(service,dep)"); e != nil {
		return e
	}
	return tx.Commit()
}
