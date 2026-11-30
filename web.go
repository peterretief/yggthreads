package main

// The page's API. Every call says who's asking (?as= for reads, "by" for a
// form), and gets only what that person's roles allow: threads.Tree.Can is the one
// check, for reading a name, processing a form at it, and giving roles.
// (Who's asking is taken on trust here; on yggstore it's the signed-in
// person.)

import (
	"encoding/json"
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"net/http"
	"sort"
	"strings"
	"time"
)

type childInfo struct {
	Name   string             `json:"name"`
	Label  string             `json:"label"`
	Kind   string             `json:"kind"`
	Title  string             `json:"title"`
	State  map[string]string  `json:"state"`
	Under  int                `json:"under"`  // names one level below it
	Now    []string           `json:"now"`    // who's in it: its children in a one-at-a-time state
	Totals map[string]float64 `json:"totals"` // its numbers and those below it, added up
	Counts []threads.Count    `json:"counts"` // names below it, by kind and status
}

// now is who a name holds at the moment: its children in a state its forms
// allow only one at a time (the patient admitted to a bed).
func now(t *threads.Tree, name string) []string {
	var out []string
	for _, f := range t.Forms(name) {
		for k, v := range f.OneAtATime {
			for _, c := range t.Children(name) {
				cn := threads.Child(name, c)
				if threads.Allowed(v, t.State(cn)[k]) {
					n, _ := t.Node(cn)
					out = append(out, n.Title+" · "+t.State(cn)[k])
				}
			}
		}
	}
	return out
}

func info(t *threads.Tree, ix *threads.Index, name string) childInfo {
	n, _ := t.Node(name)
	st := t.State(name)
	for k := range st {
		if strings.HasPrefix(k, "role:") {
			delete(st, k)
		}
	}
	return childInfo{Name: name, Label: n.Label, Kind: n.Kind, Title: n.Title,
		State: st, Under: len(t.Children(name)), Now: now(t, name),
		Totals: ix.Totals(name), Counts: ix.Counts(name)}
}

func handler(t *threads.Tree, ix *threads.Index, built int, buildTime time.Duration, k *threads.Keeper) http.Handler {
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
		name, as := r.URL.Query().Get("name"), strings.TrimSpace(r.URL.Query().Get("as"))
		n, err := t.Node(name)
		if err != nil {
			reply(w, nil, err)
			return
		}
		// The top: the places this person has a role, and the forms that
		// start an app (anyone may).
		if name == "" {
			kids := []childInfo{}
			for _, p := range t.Places(as) {
				kids = append(kids, info(t, ix, p))
			}
			reply(w, map[string]any{"node": n, "state": map[string]string{}, "children": kids, "forms": t.Forms(""),
				"entries": []threads.Entry{}, "refs": map[string]any{}, "links": map[string]any{}, "people": []any{},
				"totals": map[string]float64{}, "counts": []threads.Count{}, "top": true}, nil)
			return
		}
		if !t.Can(as, "read", name) {
			reply(w, nil, fmt.Errorf("%s has no role at %s or above it", orSomeone(as), name))
			return
		}
		kids := []childInfo{}
		for _, c := range t.Children(name) {
			kids = append(kids, info(t, ix, threads.Child(name, c)))
		}
		entries := t.Entries(name)
		if entries == nil {
			entries = []threads.Entry{}
		}
		forms := []threads.Form{}
		for _, f := range t.Forms(name) {
			if (f.Roles && t.Can(as, "roles", name)) || (!f.Roles && t.Can(as, "process", name)) {
				forms = append(forms, f)
			}
		}
		// ref fields: the names they can pick; copies: the live status of
		// what they're about.
		refs := map[string][]map[string]string{}
		for _, f := range forms {
			for _, fd := range f.Fields {
				if fd.Type == "ref" && refs[fd.Kind] == nil {
					refs[fd.Kind] = []map[string]string{}
					for _, r := range t.OfKind(fd.Kind, name) {
						rn, _ := t.Node(r)
						refs[fd.Kind] = append(refs[fd.Kind], map[string]string{"name": r, "title": rn.Title})
					}
				}
			}
		}
		links := map[string]map[string]string{}
		for _, e := range entries {
			if e.Link != "" && links[e.Link] == nil {
				links[e.Link] = map[string]string{"status": t.State(e.Link)["status"]}
			}
		}
		// Who has a role here (given at this name).
		type person struct {
			Person string `json:"person"`
			Role   string `json:"role"`
		}
		people := []person{}
		for k, v := range t.State(name) {
			if p, ok := strings.CutPrefix(k, "role:"); ok {
				people = append(people, person{p, v})
			}
		}
		sort.Slice(people, func(i, j int) bool { return people[i].Person < people[j].Person })
		me := info(t, ix, name)
		reply(w, map[string]any{"node": n, "state": me.State, "children": kids, "forms": forms, "entries": entries,
			"refs": refs, "links": links, "people": people, "totals": me.Totals, "counts": me.Counts,
			"app": t.AppOf(name).Title}, nil)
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
		es, err := t.Submit(in.At, in.Form, in.Target, in.Fields, in.By, time.Now())
		if len(es) > 0 {
			if err2 := ix.Add(es...); err == nil {
				err = err2
			}
		}
		var first threads.Entry
		if len(es) > 0 {
			first = es[0]
		}
		reply(w, map[string]any{"entry": first, "copies": len(es) - 1}, err)
	})

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		as := strings.TrimSpace(v.Get("as"))
		q := threads.Query{Words: v.Get("q"), Under: v.Get("under"), Form: v.Get("form"), By: v.Get("by"), Limit: 100}
		if v.Get("limit") == "20" {
			q.Limit = 20
		}
		// Only what this person can read: under a name they can, or
		// everywhere they have a role.
		if q.Under != "" && !t.Can(as, "read", q.Under) {
			reply(w, nil, fmt.Errorf("%s has no role at %s or above it", orSomeone(as), q.Under))
			return
		}
		if q.Under == "" {
			q.Within = t.Places(as)
			if len(q.Within) == 0 {
				reply(w, map[string]any{"entries": []threads.Entry{}, "total": 0, "ms": 0}, nil)
				return
			}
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
			es = []threads.Entry{}
		}
		reply(w, map[string]any{"entries": es, "total": total, "ms": float64(time.Since(start).Microseconds()) / 1000}, err)
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"entries": ix.Count(), "built_from": built, "build_ms": buildTime.Milliseconds(), "forms": ix.Forms(), "kept": k.Status()}, nil)
	})
	return mux
}

func orSomeone(as string) string {
	if as == "" {
		return "someone unnamed"
	}
	return as
}
