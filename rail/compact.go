package rail

import (
	"encoding/gob"
	"errors"
	"os"
	"slices"
	"sort"
)

// compactFile is a private, rebuildable cache. IDs in the connection lists
// refer to this catalog, never to external files or a previous import.
type compactFile struct {
	Version  int
	Catalog  Rail
	IDs      []string
	Services map[string][]connection
}

type connection struct{ Dep, Arr, Src, Dst, Train uint32 }

func BuildCompact(src, path string) error {
	file := compactFile{Version: 1, Services: make(map[string][]connection)}
	ids := make(map[string]uint32)
	intern := func(id string) uint32 {
		if n, ok := ids[id]; ok {
			return n
		}
		n := uint32(len(file.IDs))
		ids[id] = n
		file.IDs = append(file.IDs, id)
		return n
	}
	err := Import(src, &file.Catalog, func(service string, e Edge) error {
		file.Services[service] = append(file.Services[service], connection{uint32(e.Dep), uint32(e.Arr), intern(e.Src), intern(e.Dst), uint32(e.N)})
		return nil
	})
	if err != nil {
		return err
	}
	for _, list := range file.Services {
		slices.Reverse(list)
		slices.SortStableFunc(list, func(a, b connection) int { return int(b.Dep) - int(a.Dep) })
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = gob.NewEncoder(f).Encode(&file); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func OpenCompact(path string) (*Rail, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var data compactFile
	if err = gob.NewDecoder(f).Decode(&data); err != nil {
		return nil, err
	}
	invalid := errors.New("invalid compact timetable")
	if data.Version != 1 {
		return nil, invalid
	}
	for _, id := range data.IDs {
		if data.Catalog.Stations[id].ID == "" {
			return nil, invalid
		}
	}
	count := 0
	for service, list := range data.Services {
		if _, ok := data.Catalog.Days[service]; !ok {
			return nil, invalid
		}
		for i, c := range list {
			if c.Train >= uint32(len(data.Catalog.Trains)) || c.Src >= uint32(len(data.IDs)) || c.Dst >= uint32(len(data.IDs)) || c.Dep > c.Arr || i > 0 && list[i-1].Dep < c.Dep {
				return nil, invalid
			}
		}
		count += len(list)
	}
	if err = data.Catalog.Validate(count); err != nil {
		return nil, err
	}
	data.Catalog.Store = &data
	return &data.Catalog, nil
}

func (c *compactFile) Close() error { return nil }

func (c *compactFile) Connections(service string, lo, hi int) ([]Edge, error) {
	list := c.Services[service]
	lower := func(t int) int { return sort.Search(len(list), func(i int) bool { return int(list[i].Dep) < t }) }
	if hi <= lo {
		return nil, nil
	}
	list = list[lower(hi):lower(lo)]
	edges := make([]Edge, len(list))
	for i, v := range list {
		edges[i] = Edge{int(v.Dep), int(v.Arr), c.IDs[v.Src], c.IDs[v.Dst], int(v.Train)}
	}
	return edges, nil
}
