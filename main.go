package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
	"github.com/unclenorton/japan-train-monitor/rail/railsql"
)

type app struct {
	mu         sync.RWMutex
	board      Board
	health     map[string]string
	configPath string
	wake       chan struct{}
	isDemo     bool
}

func (a *app) read() Board { a.mu.RLock(); defer a.mu.RUnlock(); return a.board }

func (a *app) update(source string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		log.Printf("%s: %v", source, err)
		a.health[source] = err.Error()
	} else {
		a.health[source] = "Updated " + time.Now().In(jst).Format("15:04:05")
	}
}

func (a *app) save(c Config) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.board.Rail == nil || a.isDemo {
		return errors.New("live timetable required")
	}
	if e := c.validate(a.board.Rail); e != nil {
		return e
	}
	payload, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(a.configPath+".new", payload, 0600); e != nil {
		return e
	}
	if e = os.Rename(a.configPath+".new", a.configPath); e != nil {
		return e
	}
	if a.board.Config.From != c.From {
		a.board.Weather = Weather{}
	}
	a.board.Config = c
	a.board.Final = time.Time{}
	a.board.Trips = nil
	a.board.Lines = nil
	a.board.Message = "Finding departures..."
	select {
	case a.wake <- struct{}{}:
	default:
	}
	return nil
}

func (a *app) routes(ctx context.Context) {
	var last Config
	var old *rail.Rail
	var blocked map[string]bool
	var due, final time.Time
	var service string
	for {
		b := a.read()
		now := time.Now().In(jst)
		c := b.Config
		cancel := b.Live.Current(now).Cancel
		changed := b.Rail != old || service != rail.ServiceDate(now) || !maps.Equal(cancel, blocked) || last.From != c.From || last.To != c.To || last.Walk != c.Walk || last.Transfer != c.Transfer
		if b.Rail != nil && (changed || !now.Before(due) || b.Trips == nil) {
			if old != nil && old != b.Rail {
				old.Close()
			}
			old, last, blocked = b.Rail, c, cancel
			if changed {
				var e error
				service = rail.ServiceDate(now)
				final, e = old.LastDeparture(c.routing(), now, blocked)
				a.update("Final train", e)
			}
			trips, err := old.Journeys(c.routing(), now, blocked)
			a.update("Routing", err)
			if trips == nil {
				trips = []rail.Journey{}
			}
			due = now.Add(15 * time.Minute)
			for _, trip := range trips {
				depart := trip.Legs[0].Depart
				if depart.Before(due) {
					due = depart
				}
				if cutoff := trip.Leave.Add(time.Second); cutoff.After(now) && cutoff.Before(due) {
					due = cutoff
				}
			}
			a.mu.Lock()
			if a.board.Rail == old && a.board.Config.From == c.From && a.board.Config.To == c.To && a.board.Config.Walk == c.Walk && a.board.Config.Transfer == c.Transfer {
				a.board.Final = final
				a.board.Trips = trips
				a.board.Lines = old.Watched(a.board.Config.routing(), trips)
				a.board.Message = "No connections in the current timetable"
				valid := false
				for _, day := range old.Days {
					if day.Active(now) {
						valid = true
						break
					}
				}
				if !valid && len(trips) == 0 {
					a.board.Message = "Timetable expired - check network and clock"
				}
				if err != nil {
					a.board.Message = "Timetable error - check settings"
				}
			}
			a.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-a.wake:
		case <-time.After(time.Second):
		}
	}
}

func (a *app) timetables(ctx context.Context, dir string) {
	for {
		b := a.read()
		r, e := refreshRail(dir, "", b.Rail, b.Config)
		a.update("Timetable", e)
		if e != nil && b.Rail == nil {
			a.mu.Lock()
			a.board.Message = "Timetable unavailable. Retrying in 5 min."
			a.mu.Unlock()
		}
		if e == nil && r != b.Rail {
			a.mu.Lock()
			a.board.Rail = r
			a.board.Trips = nil
			a.board.Final = time.Time{}
			a.board.Message = "Finding departures..."
			a.mu.Unlock()
		}
		wait := 24 * time.Hour
		if e != nil {
			wait = 5 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (a *app) realtime(ctx context.Context, alerts bool) {
	file, key := "rail_positions.pb", "Trains"
	if alerts {
		file, key = "rail_alerts.pb", "Alerts"
	}
	for {
		start := time.Now()
		data, err := rail.SmallFeed(rail.Base + file)
		var l rail.Live
		if err == nil {
			err = l.Parse(data, alerts, time.Now())
		}
		if err == nil {
			a.mu.Lock()
			v := &a.board.Live
			if alerts {
				v.Alerts, v.Notices = l.Alerts, l.Notices
			} else {
				v.LineCancel = l.LineCancel
				v.Trips, v.Delay, v.Cancel, v.Worst = l.Trips, l.Delay, l.Cancel, l.Worst
			}
			a.mu.Unlock()
		}
		a.update(key, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(start.Add(30 * time.Second))):
		}
	}
}

func (a *app) weather(ctx context.Context) {
	var last string
	var next time.Time
	for {
		b := a.read()
		if b.Rail != nil && (last != b.Config.From || !time.Now().Before(next)) {
			last = b.Config.From
			w, e := forecast(b.Rail.Stations[last])
			a.update("Weather", e)
			next = time.Now().Add(15 * time.Minute)
			if e != nil {
				next = time.Now().Add(time.Minute)
			} else {
				a.mu.Lock()
				if a.board.Config.From == last {
					a.board.Weather = w
				}
				a.mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func renderLoop(ctx context.Context, a *app, s *screen) {
	r := newRenderer()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	frame := 0
	for {
		now := time.Now().In(jst)
		b := a.read()
		if b.Config.Animate {
			frame = int(now.Unix()%86400)*4 + now.Nanosecond()/250000000
		} else {
			frame = 0
		}
		if e := s.show(r.render(b, now, frame), b.Config, now); e != nil {
			log.Fatal(e)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func main() {
	dir := flag.String("data", "data", "directory for settings and SQLite timetable")
	source := flag.String("import", "", "import local Tokyo rail.zip instead of checking online")
	listen := flag.String("listen", "127.0.0.1:8080", "settings address (empty to disable)")
	fb := flag.String("fb", "", "Linux framebuffer, e.g. /dev/fb1")
	light := flag.String("backlight", "", "optional writable sysfs backlight directory")
	demoMode := flag.Bool("demo", false, "offline design preview with example data")
	pngPath := flag.String("snapshot", "", "render a PNG then exit")
	at := flag.String("at", "", "snapshot JST time, YYYY-MM-DDTHH:MM:SS")
	offline := flag.Bool("offline", false, "only use cached schedule")
	flag.Parse()
	now := time.Now().In(jst)
	check := func(e error) {
		if e != nil {
			log.Fatal(e)
		}
	}
	if *at != "" {
		if *pngPath == "" {
			log.Fatal("-at requires -snapshot")
		}
		var e error
		now, e = time.ParseInLocation("2006-01-02T15:04:05", *at, jst)
		check(e)
	}
	a := &app{health: map[string]string{}, configPath: filepath.Join(*dir, "settings.json"), wake: make(chan struct{}, 1), isDemo: *demoMode}
	a.board = Board{Config: defaults(), Message: "Loading rail timetable..."}
	if *demoMode {
		a.board = demo(now)
	} else {
		check(os.MkdirAll(*dir, 0700))
		if data, e := os.ReadFile(a.configPath); e == nil {
			check(json.Unmarshal(data, &a.board.Config))
		} else if !os.IsNotExist(e) {
			check(e)
		}
		r, e := railsql.Open(filepath.Join(*dir, "rail.db"))
		if *source != "" || e != nil && !*offline && *pngPath != "" {
			if r != nil {
				r.Close()
			}
			r, e = refreshRail(*dir, *source, nil, a.board.Config)
		}
		if e != nil && (*offline || *source != "" || *pngPath != "") {
			check(e)
		}
		if r != nil {
			check(a.board.Config.validate(r))
			a.board.Rail = r
			a.health["Timetable"] = "Cached"
		}
	}
	if *pngPath != "" {
		b := a.board
		if !*demoMode {
			var e error
			b.Trips, e = b.Rail.Journeys(b.Config.routing(), now, nil)
			check(e)
			b.Lines = b.Rail.Watched(b.Config.routing(), b.Trips)
			b.Final, e = b.Rail.LastDeparture(b.Config.routing(), now, nil)
			check(e)
			b.Message = "No connections in the current timetable"
		}
		check(os.WriteFile(*pngPath, encodePNG(newRenderer().render(b, now, 0)), 0644))
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if !*demoMode {
		if !*offline {
			if *source == "" {
				go a.timetables(ctx, *dir)
			}
			go a.realtime(ctx, false)
			go a.realtime(ctx, true)
			go a.weather(ctx)
		}
		go a.routes(ctx)
	} else {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Minute):
					a.mu.Lock()
					a.board = demo(time.Now().In(jst))
					a.mu.Unlock()
				}
			}
		}()
	}
	if *listen != "" {
		srv := &http.Server{Addr: *listen, Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second}
		log.Printf("Settings and preview at http://%s", *listen)
		go func() {
			if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
				log.Fatal(e)
			}
		}()
		defer srv.Close()
	}
	if *fb != "" {
		screen, e := openScreen(*fb)
		check(e)
		check(screen.backlight(*light))
		renderLoop(ctx, a, screen)
	} else if *listen == "" {
		log.Fatal("choose a display or listen address")
	} else {
		<-ctx.Done()
	}
}
