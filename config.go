package main

import (
	"errors"

	"github.com/unclenorton/japan-train-monitor/rail"
	"github.com/unclenorton/japan-train-monitor/rail/railsql"
)

const defaultFrom = "Ueno"
const defaultTo = "Shinjuku"
const dateFormat = "20060102"

var jst = rail.JST

type Config struct {
	From, To       string
	Walk, Transfer int
	Extra          []string
	Brightness     int
	Dim, Animate   bool
}

func defaults() Config { return Config{defaultFrom, defaultTo, 5, 5, nil, 100, true, true} }

func (c Config) routing() rail.Config {
	return rail.Config{From: c.From, To: c.To, Walk: c.Walk, Transfer: c.Transfer, Extra: c.Extra}
}

func (c Config) validate(r *rail.Rail) error {
	err := c.routing().Validate(r)
	if errors.Is(err, rail.ErrMargins) || c.Brightness < 5 || c.Brightness > 100 {
		return errors.New("check walking time, transfer time and brightness")
	}
	return err
}

func refreshRail(dir, source string, old *rail.Rail, c Config) (*rail.Rail, error) {
	return rail.Refresh(dir, "rail.db", source, old, railsql.Build, railsql.Open, c.validate)
}
