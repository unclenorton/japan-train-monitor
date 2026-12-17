// Package railsql keeps the monitor's SQLite file format out of mobile builds.
package railsql

import (
	"database/sql"
	"encoding/json"
	"os"

	"github.com/unclenorton/japan-train-monitor/rail"
	_ "modernc.org/sqlite"
)

type Store struct{ *sql.DB }

func (s Store) Connections(service string, lo, hi int) ([]rail.Edge, error) {
	rows, err := s.Query("SELECT dep,arr,src,dst,train FROM edge WHERE service=? AND dep>=? AND dep<? ORDER BY dep DESC,rowid DESC", service, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rail.Edge
	for rows.Next() {
		var e rail.Edge
		if err = rows.Scan(&e.Dep, &e.Arr, &e.Src, &e.Dst, &e.N); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func Open(path string) (*rail.Rail, error) {
	if _, e := os.Stat(path); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	r := &rail.Rail{Store: Store{db}}
	var b []byte
	var n int
	if e = db.QueryRow("SELECT data,(SELECT count(*) FROM edge) FROM catalog").Scan(&b, &n); e == nil {
		e = json.Unmarshal(b, r)
	}
	if e == nil {
		e = r.Validate(n)
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return r, nil
}

func Build(src, path string) error {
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
	stmt, e := tx.Prepare("INSERT INTO edge VALUES(?,?,?,?,?,?)")
	if e != nil {
		return e
	}
	defer stmt.Close()
	var r rail.Rail
	if e = rail.Import(src, &r, func(service string, edge rail.Edge) error {
		_, err := stmt.Exec(service, edge.Dep, edge.Arr, edge.Src, edge.Dst, edge.N)
		return err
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
