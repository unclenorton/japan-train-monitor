package main

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
)

//go:embed assets/settings.html
var settingsHTML []byte

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(settingsHTML)
	})
	var mu sync.Mutex
	render := newRenderer()
	var png []byte
	var rendered time.Time
	mux.HandleFunc("GET /preview.png", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if time.Since(rendered) >= 500*time.Millisecond {
			b := a.read()
			rendered = time.Now().In(jst)
			frame := 0
			if b.Config.Animate {
				frame = int(rendered.Unix()%86400)*4 + rendered.Nanosecond()/250000000
			}
			png = encodePNG(render.render(b, rendered, frame))
		}
		data := png
		mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		b := a.read()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"config": b.Config, "demo": a.isDemo, "ready": b.Rail != nil, "stations": stations(b), "lines": lines(b)})
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		b := a.read()
		l := b.Live.Current(time.Now())
		h := map[string]string{}
		a.mu.RLock()
		for k, v := range a.health {
			h[k] = v
		}
		a.mu.RUnlock()
		if l.Worst == nil {
			h["Trains"] = "Scheduled only"
		}
		if l.Notices == nil {
			h["Alerts"] = "Unavailable"
		}
		if !rail.Fresh(time.Now(), b.Weather.At, 90*time.Minute) {
			h["Weather"] = "Unavailable"
		}
		notices := map[string]string{}
		for _, line := range b.Lines {
			if m, ok := l.Notices[line.ID]; ok {
				notices[line.Code] = m
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"health": h, "alerts": notices, "trips": b.Trips, "last": b.lastNotice(time.Now()), "watch": b.Lines, "ready": b.Rail != nil})
	})
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
			http.Error(w, "JSON required", 415)
			return
		}
		var cfg Config
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		d.DisallowUnknownFields()
		if d.Decode(&cfg) != nil {
			http.Error(w, "Invalid configuration", 400)
			return
		}
		if e := a.save(cfg); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		w.WriteHeader(204)
	})
	password := os.Getenv("MONITOR_PASSWORD")
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		if password != "" {
			_, p, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(p), []byte(password)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Train monitor"`)
				http.Error(w, "Sign in", 401)
				return
			}
		}
		protected.ServeHTTP(w, r)
	})
}

func stations(b Board) map[string]rail.Station {
	if b.Rail != nil {
		return b.Rail.Stations
	}
	return nil
}

func lines(b Board) map[string]rail.Line {
	if b.Rail != nil {
		return b.Rail.Lines
	}
	return nil
}
