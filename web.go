package main

// The page's API. Every call says who's asking (?as= for reads, "by" for a
// form), and gets only what that person's roles allow: threads.Tree.Can is the one
// check, for reading a name, processing a form at it, and giving roles.
// (Who's asking is taken on trust here; on yggstore it's the signed-in
// person.)

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"maps"
	"net/http"
	"net/url"
	"rsc.io/qr"
	"slices"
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
	Under  int                `json:"under"`           // names one level below it
	Now    []string           `json:"now"`             // who's in it: its children in a one-at-a-time state
	Totals map[string]float64 `json:"totals"`          // its numbers and those below it, added up
	Counts []threads.Count    `json:"counts"`          // names below it, by kind and status
	Code   string             `json:"code,omitempty"`  // its barcode
	Names  map[string]string  `json:"names,omitempty"` // titles of the names its state holds (a customer)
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

// names are the titles of the names a state holds (customer = eh.c-016).
func names(t *threads.Tree, st map[string]string) map[string]string {
	out := map[string]string{}
	for _, v := range st {
		nameOf(t, v, out)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// nameOf puts v's title in out, if v is a name (with a dot) in the tree.
func nameOf(t *threads.Tree, v string, out map[string]string) {
	if _, ok := out[v]; ok || !strings.Contains(v, ".") || !threads.ValidName(v) || !t.Exists(v) {
		return
	}
	n, _ := t.Node(v)
	out[v] = n.Title
}

// entryNames are the titles of the names entries mention: in their
// fields, what they set, and what a copy is about.
func entryNames(t *threads.Tree, es []threads.Entry, out map[string]string) map[string]string {
	if out == nil {
		out = map[string]string{}
	}
	for _, e := range es {
		for _, v := range e.Fields {
			nameOf(t, v, out)
		}
		for _, v := range e.Sets {
			nameOf(t, v, out)
		}
		if e.Link != "" {
			nameOf(t, e.Link, out)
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
		Totals: ix.Totals(name), Counts: ix.Counts(name), Code: t.Barcode(name), Names: names(t, st)}
}

func handler(t *threads.Tree, ix *threads.Index, built int, buildTime time.Duration, k *threads.Keeper) *http.ServeMux {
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
		blocked := map[string]string{} // form: why it can't be processed now
		for _, f := range t.Forms(name) {
			if (f.Roles && t.Can(as, "roles", name)) || (!f.Roles && t.Can(as, "process", name)) {
				forms = append(forms, f)
				if why := t.Blocked(name, f); why != "" {
					blocked[f.Name] = why
				}
			}
		}
		// ref fields: the names they can pick; copies: the live status of
		// what they're about.
		scan := []threads.Form{}
		if a := t.AppOf(name); a != nil {
			scan = a.ScanForms()
		}
		refs := map[string][]map[string]string{}
		for _, f := range append(slices.Clone(forms), scan...) {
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
		// with: whether it's this name's now (its customer, who it's assigned to).
		links := map[string]map[string]any{}
		for _, e := range entries {
			if e.Link != "" && links[e.Link] == nil {
				st := t.State(e.Link)
				with := false
				for _, v := range st {
					with = with || v == name
				}
				links[e.Link] = map[string]any{"status": st["status"], "with": with}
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
		reply(w, map[string]any{"node": n, "state": me.State, "children": kids, "forms": forms, "blocked": blocked, "entries": entries,
			"refs": refs, "links": links, "people": people, "totals": me.Totals, "counts": me.Counts,
			"app": t.AppOf(name).Title, "code": me.Code, "names": entryNames(t, entries, maps.Clone(me.Names)), "scan": scan}, nil)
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
		reply(w, map[string]any{"entries": es, "total": total, "ms": float64(time.Since(start).Microseconds()) / 1000, "names": entryNames(t, es, nil)}, err)
	})

	// A barcode scanned: the name it's on, under the top name of where
	// the person is, or anywhere they have a role.
	mux.HandleFunc("GET /api/scan", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		as, at, code := strings.TrimSpace(v.Get("as")), v.Get("at"), strings.TrimSpace(v.Get("code"))
		tops := []string{threads.Top(at)}
		if at == "" {
			tops = t.Places(as)
		}
		for _, top := range tops {
			if name, ok := t.Find(top, code); ok && t.Can(as, "read", name) {
				reply(w, info(t, ix, name), nil)
				return
			}
		}
		reply(w, nil, fmt.Errorf("nothing you can see has the barcode %s", code))
	})

	// Labels to print: every name at or under one that has a barcode.
	mux.HandleFunc("GET /api/labels", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		as, under := strings.TrimSpace(v.Get("as")), v.Get("under")
		if !t.Can(as, "read", under) {
			reply(w, nil, fmt.Errorf("%s has no role at %s or above it", orSomeone(as), under))
			return
		}
		type label struct {
			Name  string `json:"name"`
			Title string `json:"title"`
			Code  string `json:"code"`
			Where string `json:"where"`
		}
		out := []label{}
		for _, nc := range t.Labelled(under) {
			n, _ := t.Node(nc[0])
			p, _ := t.Node(threads.Parent(nc[0]))
			out = append(out, label{nc[0], n.Title, nc[1], p.Title})
		}
		top, _ := t.Node(threads.Top(under))
		reply(w, map[string]any{"labels": out, "company": top.Title}, nil)
	})
	for _, page := range []string{"labels", "button", "board", "demo", "status", "time", "invoice", "hours"} {
		mux.HandleFunc("GET /"+page, func(w http.ResponseWriter, r *http.Request) {
			b, _ := files.ReadFile(page + ".html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
			w.Write(b)
		})
	}

	// Every name of a kind under one (the open alarms under a company), each
	// with its thread, and its parent's (the client: address, code words).
	// except=closed leaves out those in that state.
	mux.HandleFunc("GET /api/kind", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		as, kind, under := strings.TrimSpace(v.Get("as")), v.Get("kind"), v.Get("under")
		if !t.Can(as, "read", under) {
			reply(w, nil, fmt.Errorf("%s has no role at %s or above it", orSomeone(as), under))
			return
		}
		var except []string
		if v.Get("except") != "" {
			except = strings.Split(v.Get("except"), "|")
		}
		type item struct {
			childInfo
			Entries []threads.Entry   `json:"entries"`
			Parent  childInfo         `json:"parent"`
			Details map[string]string `json:"details"` // the fields its parent was made with
		}
		out := []item{}
		for _, name := range t.OfKind(kind, under) {
			if name != under && !strings.HasPrefix(name, under+".") {
				continue
			}
			if slices.Contains(except, t.State(name)["status"]) {
				continue
			}
			es := t.Entries(name)
			p := threads.Parent(name)
			it := item{childInfo: info(t, ix, name), Entries: es, Parent: info(t, ix, p), Details: map[string]string{}}
			for _, e := range t.Entries(p) {
				if e.Node == p && e.Link == "" && len(e.Fields) > 0 {
					it.Details = e.Fields // the first: what made it
					break
				}
			}
			if it.Entries == nil {
				it.Entries = []threads.Entry{}
			}
			out = append(out, it)
		}
		sort.Slice(out, func(i, j int) bool { return first(out[i].Entries).After(first(out[j].Entries)) })
		top := info(t, ix, under)
		reply(w, map[string]any{"items": out, "under": top}, nil)
	})

	// Everyone with a role under a top name, each with a short link (/p/SLUG)
	// to the page that suits them; key is what a link needs to skip the
	// password prompt (when the page has one).
	mux.HandleFunc("GET /api/people", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		as, under := strings.TrimSpace(v.Get("as")), v.Get("under")
		if !t.Can(as, "read", under) {
			reply(w, nil, fmt.Errorf("%s has no role at %s or above it", orSomeone(as), under))
			return
		}
		top, _ := t.Node(under)
		reply(w, map[string]any{"people": people(t, threads.Top(under)), "title": top.Title, "key": r.Header.Get("X-Link-Key")}, nil)
	})
	mux.HandleFunc("GET /p/{slug}", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		for _, top := range t.Children("") {
			for _, p := range people(t, top) {
				if p.Slug == slug {
					http.Redirect(w, r, p.Page, http.StatusFound)
					return
				}
			}
		}
		http.NotFound(w, r)
	})
	// A QR code (PNG) for a link on the demo page.
	mux.HandleFunc("GET /qr", func(w http.ResponseWriter, r *http.Request) {
		text := r.URL.Query().Get("text")
		code, err := qr.Encode(text, qr.M)
		if err != nil || len(text) > 300 {
			http.Error(w, "can't make that a QR code", http.StatusBadRequest)
			return
		}
		code.Scale = 6
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(code.PNG())
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"entries": ix.Count(), "built_from": built, "build_ms": buildTime.Milliseconds(), "forms": ix.Forms(), "kept": k.Status()}, nil)
	})
	return mux
}

// pretendRoutes: with serve -pretend, a page may make a demo sensor say a
// line (FALL, OPEN, MOTION...), as if its hardware had.
func pretendRoutes(mux *http.ServeMux, t *threads.Tree, p *pretendModems) {
	mux.HandleFunc("GET /api/pretend", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"on":true}`))
	})
	mux.HandleFunc("POST /api/pretend", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, Say, As string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		err := error(nil)
		switch {
		case t.KindOf(in.Name) != "device":
			err = fmt.Errorf("no sensor %s", in.Name)
		case !t.Can(strings.TrimSpace(in.As), "read", in.Name):
			err = fmt.Errorf("%s has no role at %s or above it", orSomeone(in.As), in.Name)
		default:
			err = p.Say(in.Name, in.Say)
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Write([]byte(`{}`))
	})
}

// person is someone with a role, where, and the page for them.
type person struct {
	Person string `json:"person"`
	Role   string `json:"role"`
	At     string `json:"at"`
	Title  string `json:"title"` // the place's
	Kind   string `json:"kind"`
	Slug   string `json:"slug"`
	Page   string `json:"page"`
}

// people are everyone with a role at or under top: at a place where an
// alarm is raised (a client), the big buttons; for a top whose app has
// alarms, the control-room board; otherwise the usual page.
func people(t *threads.Tree, top string) []person {
	a := t.AppOf(top)
	if a == nil {
		return nil
	}
	names := []string{top}
	for k := range a.Kinds {
		for _, n := range t.OfKind(k, top) {
			if n != top {
				names = append(names, n)
			}
		}
	}
	_, alarms := a.Kinds["alarm"]
	_, timesheet := a.Kinds["time"]
	out := []person{}
	seen := map[string]bool{}
	for _, name := range names {
		for k, role := range t.State(name) {
			who, ok := strings.CutPrefix(k, "role:")
			if !ok || who == SensorGateway || seen[who] {
				continue
			}
			seen[who] = true
			n, _ := t.Node(name)
			q := "?as=" + url.QueryEscape(who) + "#"
			page := "/" + q + name
			raise := slices.ContainsFunc(t.Forms(name), func(f threads.Form) bool {
				return f.Target == "new" && len(f.OneAtATime) > 0 && slices.ContainsFunc(f.Fields, func(fd threads.Field) bool { return fd.Type == "choice" })
			})
			switch {
			case raise:
				page = "/button" + q + name
			case alarms:
				page = "/board" + q + top
			case timesheet && name == top:
				page = "/time" + q + top
			}
			out = append(out, person{Person: who, Role: role, At: name, Title: n.Title, Kind: n.Kind, Slug: threads.LabelFrom(who), Page: page})
		}
	}
	sort.Slice(out, func(i, j int) bool { // the company's people first, then place by place
		di, dj := strings.Count(out[i].At, "."), strings.Count(out[j].At, ".")
		if di != dj {
			return di < dj
		}
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Person < out[j].Person
	})
	return out
}

// first is when a thread began.
func first(es []threads.Entry) time.Time {
	if len(es) == 0 {
		return time.Time{}
	}
	return es[0].At
}

func orSomeone(as string) string {
	if as == "" {
		return "someone unnamed"
	}
	return as
}

// withPassword asks for one shared password (any user name) before the page
// opens: a light gate for a page reached from outside. The browser remembers
// it for the session.
func withPassword(pw string, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(pw))
	// A link's key: stands for the password in a link or QR code (?k=), and
	// is then kept as a cookie, so a phone that scans one is simply in.
	k := sha256.Sum256([]byte("yggthreads link key:" + pw))
	key := hex.EncodeToString(k[:12])
	same := func(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("k") != "" && same(q.Get("k"), key) {
			http.SetCookie(w, &http.Cookie{Name: "yggthreads-key", Value: key, Path: "/", MaxAge: 30 * 24 * 3600, HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
			q.Del("k")
			u := *r.URL
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.String(), http.StatusFound)
			return
		}
		c, _ := r.Cookie("yggthreads-key")
		_, got, _ := r.BasicAuth()
		sum := sha256.Sum256([]byte(got))
		if subtle.ConstantTimeCompare(sum[:], want[:]) != 1 && (c == nil || !same(c.Value, key)) {
			w.Header().Set("WWW-Authenticate", `Basic realm="yggthreads", charset="UTF-8"`)
			http.Error(w, "This page needs the password.", http.StatusUnauthorized)
			return
		}
		r.Header.Set("X-Link-Key", key)
		next.ServeHTTP(w, r)
	})
}
