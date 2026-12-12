package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"google.golang.org/protobuf/proto"
)

const base = "https://mkuran.pl/gtfs/tokyo/"

func fetch(url, etag string, timeout time.Duration, limit int64, w io.Writer) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "JapanTrainMonitor/1.0 (personal departure board)")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	client := http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 && etag != "" {
		return etag, nil
	}
	if resp.StatusCode != 200 {
		return "", errors.New(resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return "", errors.New("feed exceeds size limit")
	}
	return resp.Header.Get("ETag"), err
}
func smallFeed(url string) ([]byte, error) {
	var b strings.Builder
	_, err := fetch(url, "", 12*time.Second, 5<<20, &b)
	return []byte(b.String()), err
}

func refreshRail(dir, source string, old *Rail, c Config) (*Rail, error) {
	path := filepath.Join(dir, "rail.db")
	tag := ""
	if source == "" {
		if old != nil {
			b, _ := os.ReadFile(path + ".etag")
			tag = string(b)
		}
		f, err := os.CreateTemp(dir, "*.zip")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		newTag, err := fetch(base+"rail.zip", tag, 3*time.Minute, 80<<20, f)
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if tag != "" && tag == newTag {
			return old, nil
		}
		tag = newTag
		source = f.Name()
	}
	tmp, err := os.CreateTemp(dir, "*.db")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err = buildDB(source, tmp.Name()); err != nil {
		return nil, err
	}
	r, err := openRail(tmp.Name())
	if err != nil {
		return nil, err
	}
	if err = c.validate(r); err == nil {
		var valid bool
		for _, cal := range r.Days {
			if cal.active(time.Now().In(jst)) {
				valid = true
			}
		}
		if !valid {
			err = errors.New("timetable not valid today")
		}
	}
	if err != nil {
		r.db.Close()
		return nil, err
	}
	// Reopen after rename so SQLite always uses the final path.
	r.db.Close()
	if err = os.Rename(tmp.Name(), path); err != nil {
		return nil, err
	}
	os.WriteFile(path+".etag", []byte(tag), 0600)
	return openRail(path)
}

type Live struct {
	Trips, Alerts      time.Time
	Delay              map[string]int
	Cancel, LineCancel map[string]bool
	Worst              map[string]int
	Notices            map[string]string
}

func fresh(now, at time.Time, ttl time.Duration) bool {
	return !at.IsZero() && now.Sub(at) <= ttl && at.Sub(now) <= time.Minute
}
func (l Live) current(now time.Time) Live {
	if !fresh(now, l.Trips, 90*time.Second) {
		l.Delay = nil
		l.Cancel = nil
		l.LineCancel = nil
		l.Worst = nil
	}
	if !fresh(now, l.Alerts, 10*time.Minute) {
		l.Notices = nil
	}
	return l
}

func (l *Live) parse(data []byte, alerts bool, now time.Time) error {
	var feed gtfs.FeedMessage
	if err := proto.Unmarshal(data, &feed); err != nil {
		return err
	}
	stamp := time.Unix(int64(feed.GetHeader().GetTimestamp()), 0)
	if alerts {
		notices := map[string]string{}
		for _, entity := range feed.Entity {
			a := entity.GetAlert()
			if a == nil {
				continue
			}
			active := len(a.ActivePeriod) == 0
			for _, p := range a.ActivePeriod {
				if int64(p.GetStart()) <= now.Unix() && (p.GetEnd() == 0 || int64(p.GetEnd()) > now.Unix()) {
					active = true
				}
			}
			if !active {
				continue
			}
			msg := a.GetEffect().String()
			for _, x := range a.GetDescriptionText().GetTranslation() {
				msg = x.GetText()
				if x.GetLanguage() == "en" {
					break
				}
			}
			for _, selector := range a.InformedEntity {
				if id := selector.GetRouteId(); id != "" {
					notices[id] = msg
				}
			}
		}
		l.Alerts, l.Notices = stamp, notices
		return nil
	}
	lineCancel := map[string]bool{}
	delay, cancel, worst := map[string]int{}, map[string]bool{}, map[string]int{}
	for _, entity := range feed.Entity {
		u := entity.GetTripUpdate()
		if u == nil {
			continue
		}
		tr := u.GetTrip()
		id := tr.GetTripId()
		if !strings.HasPrefix(id, "JR-East.") || tr.GetStartDate() != "" && tr.GetStartDate() != serviceDate(now) {
			continue
		}
		if u.GetTimestamp() != 0 && !fresh(now, time.Unix(int64(u.GetTimestamp()), 0), 90*time.Second) {
			continue
		}
		parts := strings.SplitN(id, ".", 3)
		if len(parts) < 3 {
			continue
		}
		line := parts[0] + "." + parts[1]
		switch tr.GetScheduleRelationship() {
		case gtfs.TripDescriptor_CANCELED, gtfs.TripDescriptor_DELETED:
			cancel[id] = true
			lineCancel[line] = true
			continue
		}
		if u.Delay == nil {
			continue
		}
		mins := int(math.Ceil(float64(u.GetDelay()) / 60))
		delay[id] = mins
		worst[line] = max(worst[line], mins)
	}
	l.LineCancel = lineCancel
	l.Trips, l.Delay, l.Cancel, l.Worst = stamp, delay, cancel, worst
	return nil
}

type Hour struct {
	At               time.Time
	Temp, Code, Rain int
}
type Weather struct {
	At         time.Time
	Station    string
	Temp, Code int
	Night      bool
	Hours      []Hour
}

func forecast(s Station) (Weather, error) {
	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.5f&longitude=%.5f&timezone=Asia%%2FTokyo&current=temperature_2m,weather_code,is_day&hourly=temperature_2m,weather_code,precipitation_probability&forecast_days=2&timeformat=unixtime", s.Lat, s.Lon)
	b, e := smallFeed(url)
	if e != nil {
		return Weather{}, e
	}
	var data struct {
		Current struct {
			Temp float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
			Day  int     `json:"is_day"`
			Time int64
		}
		Hourly struct {
			Time []int64
			Temp []float64 `json:"temperature_2m"`
			Code []int     `json:"weather_code"`
			Rain []int     `json:"precipitation_probability"`
		}
	}
	if e = json.Unmarshal(b, &data); e != nil {
		return Weather{}, e
	}
	h, v := data.Hourly, data.Current
	n := len(h.Time)
	if n < 12 || len(h.Temp) != n || len(h.Code) != n || len(h.Rain) != n || v.Time == 0 {
		return Weather{}, errors.New("incomplete weather")
	}
	w := Weather{At: time.Unix(v.Time, 0), Station: s.ID, Temp: int(math.Round(v.Temp)), Code: v.Code, Night: v.Day == 0}
	for i, t := range h.Time {
		w.Hours = append(w.Hours, Hour{time.Unix(t, 0).In(jst), int(math.Round(h.Temp[i])), h.Code[i], h.Rain[i]})
	}
	return w, nil
}
