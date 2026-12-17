package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/unclenorton/japan-train-monitor/rail"
)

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

func forecast(s rail.Station) (Weather, error) {
	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.5f&longitude=%.5f&timezone=Asia%%2FTokyo&current=temperature_2m,weather_code,is_day&hourly=temperature_2m,weather_code,precipitation_probability&forecast_days=2&timeformat=unixtime", s.Lat, s.Lon)
	b, e := rail.SmallFeed(url)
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
