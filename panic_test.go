package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/peterretief/yggthreads/threads"
)

// The panic app: a client raises an alarm, only one at a time, can cancel
// it but not send officers; the control room takes it, sends, closes; the
// board's call lists what's open, with the client's details.
func TestPanic(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	if _, err := LoadExample(tr, "panic", time.Now()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	client, by := "guard.north.c-001", "Mrs Pillay"
	sub := func(at, form, target string, f map[string]string, who string) error {
		_, err := tr.Submit(at, form, target, f, who, now)
		return err
	}
	if err := sub(client, "panic", "a1", map[string]string{"what": "Panic"}, by); err != nil {
		t.Fatal(err)
	}
	if err := sub(client, "panic", "a2", map[string]string{"what": "Fire"}, by); err == nil || !strings.Contains(err.Error(), "is raised here already") {
		t.Fatalf("a second alarm while one is open: %v", err)
	}
	if err := sub(client+".a1", "send", "", map[string]string{"officer": "Unit 7"}, by); err == nil {
		t.Fatal("a client sent an officer")
	}
	if err := sub(client, "panic", "a3", map[string]string{"what": "Panic"}, "Mr Smith"); err == nil {
		t.Fatal("someone else's client pressed here")
	}

	ix, _, err := threads.Build(filepath.Join(dir, "index.sqlite"), tr)
	if err != nil {
		t.Fatal(err)
	}
	h := handler(tr, ix, 0, 0, nil)
	open := func(as string) []map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/kind?kind=alarm&except=closed&under=guard&as="+url.QueryEscape(as), nil))
		var out struct {
			Items []map[string]any `json:"items"`
			Error string           `json:"error"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		if out.Error != "" {
			t.Fatal(out.Error)
		}
		return out.Items
	}
	items := open("Controller Jacobs")
	if len(items) != 1 || items[0]["name"] != client+".a1" || items[0]["details"].(map[string]any)["duress"] == "" {
		t.Fatalf("open alarms: %v", items)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/kind?kind=alarm&under=guard&as=Mrs+Pillay", nil))
	if w.Code != 400 {
		t.Fatalf("a client read the whole company's alarms: %d", w.Code)
	}

	for _, s := range []struct {
		form, who string
		f         map[string]string
	}{
		{"take", "Controller Jacobs", map[string]string{"call": "Needs help"}},
		{"send", "Controller Jacobs", map[string]string{"officer": "Unit 3 (Sgt Khumalo)"}},
		{"arrive", "Sgt Khumalo", map[string]string{"found": "All quiet"}},
		{"close", "Sgt Khumalo", map[string]string{"outcome": "False alarm"}},
	} {
		es, err := tr.Submit(client+".a1", s.form, "", s.f, s.who, now)
		if err != nil {
			t.Fatalf("%s: %v", s.form, err)
		}
		ix.Add(es...)
	}
	if st := tr.State(client + ".a1"); st["status"] != "closed" || st["officer"] != "Unit 3 (Sgt Khumalo)" {
		t.Fatalf("closed alarm: %v", st)
	}
	if items := open("Controller Jacobs"); len(items) != 0 {
		t.Fatalf("still open: %v", items)
	}
	// Closed, a new one may be raised.
	if err := sub(client, "panic", "a4", map[string]string{"what": "Medical"}, by); err != nil {
		t.Fatal(err)
	}
}

// The demo's links: everyone with a role gets one, a client's opens the big
// buttons, the control room's the board; ?k= stands for the password once
// and leaves a cookie.
func TestDemoLinks(t *testing.T) {
	tr := testTree(t, t.TempDir())
	if _, err := LoadExample(tr, "panic", time.Now()); err != nil {
		t.Fatal(err)
	}
	ps := people(tr, "guard")
	pages := map[string]string{}
	for _, p := range ps {
		pages[p.Slug] = p.Page
	}
	if pages["mrs-pillay"] != "/button?as=Mrs+Pillay#guard.north.c-001" || pages["controller-jacobs"] != "/board?as=Controller+Jacobs#guard" {
		t.Fatalf("pages: %v", pages)
	}
	if _, ok := pages["sensor-gateway"]; ok || len(ps) < 25 {
		t.Fatalf("%d people: %v", len(ps), pages)
	}
	ix, _, err := threads.Build(filepath.Join(t.TempDir(), "ix.sqlite"), tr)
	if err != nil {
		t.Fatal(err)
	}
	h := withPassword("secret", handler(tr, ix, 0, 0, nil))
	get := func(path string, c *http.Cookie) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		h.ServeHTTP(w, r)
		return w
	}
	if w := get("/p/mrs-pillay", nil); w.Code != 401 {
		t.Fatalf("no password: %d", w.Code)
	}
	if w := get("/p/mrs-pillay?k=wrong", nil); w.Code != 401 {
		t.Fatalf("a wrong key: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/api/people?under=guard&as=Controller+Jacobs", nil)
	r.SetBasicAuth("demo", "secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var d struct{ Key string }
	json.Unmarshal(w.Body.Bytes(), &d)
	w = get("/p/mrs-pillay?k="+d.Key, nil)
	cs := w.Result().Cookies()
	if w.Code != 302 || len(cs) != 1 || w.Header().Get("Location") != "/p/mrs-pillay" {
		t.Fatalf("key link: %d %v %s", w.Code, cs, w.Header().Get("Location"))
	}
	if w := get("/p/mrs-pillay", cs[0]); w.Code != 302 || w.Header().Get("Location") != pages["mrs-pillay"] {
		t.Fatalf("with the cookie: %d %s", w.Code, w.Header().Get("Location"))
	}
}
