package main

import (
	"encoding/json"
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
