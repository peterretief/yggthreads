package main

import (
	"encoding/json"
	"net/http"
	"time"
)

type childInfo struct {
	Name  string            `json:"name"`
	Label string            `json:"label"`
	Kind  string            `json:"kind"`
	Title string            `json:"title"`
	State map[string]string `json:"state"`
	Under int               `json:"under"` // names one level below it
	Now   []string          `json:"now"`   // who's in it: its children in a one-at-a-time state
}

// now is who a name holds at the moment: its children in a state its forms
// allow only one at a time (the patient admitted to a bed).
func now(t *Tree, name string) []string {
	var out []string
	for _, f := range t.Forms(name) {
		for k, v := range f.OneAtATime {
			for _, c := range t.Children(name) {
				cn := child(name, c)
				if t.State(cn)[k] == v {
					n, _ := t.Node(cn)
					out = append(out, n.Title+" · "+v)
				}
			}
		}
	}
	return out
}

func handler(t *Tree, ix *Index, built int, buildTime time.Duration) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := files.ReadFile("page.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		w.Write(b)
	})

	mux.HandleFunc("GET /api/node", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		n, err := t.Node(name)
		if err != nil {
			reply(w, nil, err)
			return
		}
		kids := []childInfo{}
		for _, c := range t.Children(name) {
			cn, _ := t.Node(child(name, c))
			kids = append(kids, childInfo{Name: cn.Name, Label: c, Kind: cn.Kind, Title: cn.Title,
				State: t.State(cn.Name), Under: len(t.Children(cn.Name)), Now: now(t, cn.Name)})
		}
		entries := t.Entries(name)
		if entries == nil {
			entries = []Entry{}
		}
		forms := t.Forms(name)
		if forms == nil {
			forms = []Form{}
		}
		reply(w, map[string]any{"node": n, "state": t.State(name), "children": kids, "forms": forms, "entries": entries}, nil)
	})

	mux.HandleFunc("POST /api/submit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			At     string            `json:"at"`
			Form   string            `json:"form"`
			Target string            `json:"target"`
			Fields map[string]string `json:"fields"`
			By     string            `json:"by"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			reply(w, nil, err)
			return
		}
		e, err := t.Submit(in.At, in.Form, in.Target, in.Fields, in.By, time.Now())
		if err == nil {
			err = ix.Add(e)
		}
		reply(w, e, err)
	})

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		q := Query{Words: v.Get("q"), Under: v.Get("under"), Form: v.Get("form"), By: v.Get("by"), Limit: 100}
		if v.Get("limit") == "20" {
			q.Limit = 20
		}
		if d, err := time.ParseInLocation("2006-01-02", v.Get("since"), time.Local); err == nil {
			q.Since = d
		}
		if d, err := time.ParseInLocation("2006-01-02", v.Get("until"), time.Local); err == nil {
			q.Before = d.AddDate(0, 0, 1)
		}
		start := time.Now()
		es, total, err := ix.Search(q)
		if es == nil {
			es = []Entry{}
		}
		reply(w, map[string]any{"entries": es, "total": total, "ms": float64(time.Since(start).Microseconds()) / 1000}, err)
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"entries": ix.Count(), "built_from": built, "build_ms": buildTime.Milliseconds(), "forms": ix.Forms()}, nil)
	})
	return mux
}
