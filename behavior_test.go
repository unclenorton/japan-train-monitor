package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
	"github.com/unclenorton/japan-train-monitor/rail/railsql"
)

func TestLastTrainAndMidnight(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, jst)
	db, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// A later train also leaves A, but misses the final connection from B.
	_, e = db.Exec(`CREATE TABLE edge(service,dep,arr,src,dst,train);
 INSERT INTO edge VALUES
 ('daily',18000,18300,'A','C',0),
 ('daily',84300,84600,'A','B',1),
 ('daily',87000,87300,'A','B',2),
 ('daily',87180,87480,'A','B',3),
 ('daily',87600,87900,'B','C',4);`)
	if e != nil {
		t.Fatal(e)
	}
	r := rail.Rail{Store: railsql.Store{DB: db}, Days: map[string]rail.Calendar{"daily": {Start: "20260101", End: "20270101", Days: "1111111"}}, Trains: []rail.Train{{ID: "first"}, {ID: "prior"}, {ID: "last"}, {ID: "miss"}, {ID: "connection"}}}
	cfg := Config{From: "A", To: "C", Walk: 5, Transfer: 5}
	at := func(m int) time.Time { return day.Add(time.Duration(m) * time.Minute) }
	for _, tc := range []struct {
		minute          int
		cancel          bool
		want            string
		last, highlight bool
	}{
		{1400, false, "prior", false, false}, {1411, false, "last", true, false}, {1420, false, "last", true, true},
		{1445, false, "last", true, true}, {1446, false, "last", true, true},
		{1449, false, "last", true, true}, {1450, false, "first", false, false}, {1400, true, "prior", true, true},
	} {
		now := at(tc.minute)
		js, e := r.Journeys(cfg.routing(), now, map[string]bool{"last": tc.cancel})
		if e != nil || len(js) == 0 {
			t.Fatalf("%d: %v", tc.minute, e)
		}
		j := js[0]
		final, err := r.LastDeparture(cfg.routing(), now, map[string]bool{"last": tc.cancel})
		if err != nil {
			t.Fatal(err)
		}
		b := Board{Config: cfg, Final: final}
		if !tc.cancel {
			if !final.Equal(at(1450)) || b.lastNotice(at(1420).Add(-time.Second)) != "" || b.lastNotice(at(1420)) != "LAST TRAIN AT 00:10" || b.lastNotice(at(1446)) != "LAST TRAIN AT 00:10" || b.lastNotice(at(1450)) != "" {
				t.Fatal("last-train notice", final)
			}
		} else if !final.Equal(at(1405)) {
			t.Fatal("canceled last train", final)
		}
		if j.Legs[0].Train.ID != tc.want || j.Last != tc.last || j.Highlight(now) != tc.highlight {
			t.Errorf("%+v got %+v", tc, j)
		}
		if tc.minute == 1420 && j.Highlight(now.Add(-time.Second)) {
			t.Error("early highlight")
		}
		if tc.minute == 1400 && !tc.cancel && (len(js) != 2 || !js[1].Last) {
			t.Error("second row should be last")
		}
	}
}

func TestFramebuffer(t *testing.T) {
	for _, size := range []int{2, 4} {
		s := screen{stride: 480*size + 8, bpp: size, offset: 4, memory: make([]byte, 320*(480*size+8)), red: field{11, 5, 0}, green: field{5, 6, 0}, blue: field{0, 5, 0}}
		if size == 4 {
			s.red, s.green, s.blue = field{16, 8, 0}, field{8, 8, 0}, field{0, 8, 0}
		}
		img := image.NewRGBA(image.Rect(0, 0, 480, 320))
		img.SetRGBA(0, 1, rgb(0xff0000))
		c := defaults()
		c.Dim = false
		if e := s.show(img, c, time.Now()); e != nil {
			t.Fatal(e)
		}
		i := s.offset + s.stride
		if size == 2 && s.memory[i+1] != 248 || size == 4 && s.memory[i+2] != 255 {
			t.Fatal("wrong pixel")
		}
		// The console clears a cursor cell without notifying the app.
		before := bytes.Clone(s.memory)
		clear(s.memory[i : i+size])
		s.show(img, c, time.Now())
		if !bytes.Equal(s.memory, before) {
			t.Fatal("console damage persisted across an unchanged frame")
		}
	}
}

func TestWeb(t *testing.T) {
	t.Setenv("MONITOR_PASSWORD", "")
	a := &app{board: demo(time.Now()), configPath: filepath.Join(t.TempDir(), "settings.json"), wake: make(chan struct{}, 1)}
	h := a.handler()
	for _, path := range []string{"/", "/preview.png", "/api/settings", "/api/status"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatal(path, w.Code)
		}
	}
	post := func(c Config, origin string) int {
		data, _ := json.Marshal(c)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		h.ServeHTTP(w, r)
		return w.Code
	}
	c := defaults()
	c.From, c.To = c.To, c.From
	if post(c, "https://elsewhere.example") != 403 || post(c, "") != 204 {
		t.Fatal("settings or origin check")
	}
	c.Walk = -1
	if post(c, "") != 400 {
		t.Fatal("invalid settings accepted")
	}
	b, e := os.ReadFile(a.configPath)
	if e != nil || json.Unmarshal(b, &c) != nil || c.From != defaultTo || c.Walk != 5 || a.read().Weather.Station != "" {
		t.Fatal("bad save", e)
	}
}
