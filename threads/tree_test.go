package threads

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// tiny is an app with a top name, items under it, and notes on them.
const tiny = `app tiny "Tiny"
role admin: process everywhere, read, give roles
role viewer: read
top form start "Start" -> new top
  title from name
  name "Name": text required
kind top
  form add "Add" -> new item
    title from name
    name "Name": text required
  form note "Note" -> item
    note "Note": text required
kind item
`

// tinyTree is a tree of the tiny app: x, with items a, b, c, each with
// a few notes, all made by Ann.
func tinyTree(t *testing.T, dir string) *Tree {
	t.Helper()
	a, err := ParseApp(tiny)
	if err != nil {
		t.Fatal(err)
	}
	tr := &Tree{Root: filepath.Join(dir, "tree"), Apps: map[string]*App{a.Name: a}}
	now := time.Now().Add(-time.Hour)
	do := func(at, form, target string, f map[string]string) {
		t.Helper()
		now = now.Add(time.Minute)
		if _, err := tr.Submit(at, form, target, f, "Ann", now); err != nil {
			t.Fatal(err)
		}
	}
	do("", "start", "x", map[string]string{"name": "Ex"})
	for _, it := range []string{"a", "b", "c"} {
		do("x", "add", it, map[string]string{"name": it})
		for i := range 3 {
			do("x", "note", it, map[string]string{"note": fmt.Sprint("note ", i)})
		}
	}
	return tr
}

// A thread is one file a name: a line cut short is skipped and doesn't
// spoil the next, and an older entry added later still reads in order.
func TestThreadFile(t *testing.T) {
	dir := t.TempDir()
	tr := tinyTree(t, dir)
	name := "x.a"
	before := tr.Entries(name)
	if len(before) == 0 {
		t.Fatal("no entries at", name)
	}
	f, err := os.OpenFile(filepath.Join(tr.dir(name), threadFile), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"id":"cut sh`)
	f.Close()
	es, err := tr.Submit("x", "add", "z9", map[string]string{"name": "Nine"}, "Ann", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Entries(name); len(got) != len(before) {
		t.Fatalf("%d entries after a cut-short line, want %d", len(got), len(before))
	}
	// An entry from the past, from another box, goes to the end of the
	// file but reads where its time puts it.
	old := before[0]
	old.ID = fmt.Sprintf("%020d-%s", before[0].At.UnixNano()-1, "0000beef")
	old.Fields = map[string]string{"note": "late"}
	old.Sets, old.Kind = nil, ""
	if fresh, err := tr.Take([]Entry{old}); err != nil || len(fresh) != 1 {
		t.Fatalf("take: %v %v", fresh, err)
	}
	if got := tr.Entries(name); got[0].ID != old.ID || len(got) != len(before)+1 {
		t.Fatalf("late entry not first: %s", got[0].ID)
	}
	if fresh, _ := tr.Take([]Entry{old}); len(fresh) != 0 {
		t.Fatal("the same entry taken twice")
	}
	if n, err := tr.Node("x.z9"); err != nil || n.Title != "Nine" || n.By != "Ann" || es[0].Node != "x.z9" {
		t.Fatalf("new name: %+v %v", n, err)
	}
}

// A program's own entries: a name made, an entry added, the same event
// from another copy (same ID) added once.
func TestAppend(t *testing.T) {
	tr := tinyTree(t, t.TempDir())
	at := time.Now()
	if ok, err := tr.Append(Entry{Node: "x.d", At: at, By: "prog", Form: "add", Kind: "item", Title: "Dee"}); !ok || err != nil {
		t.Fatalf("make: %v %v", ok, err)
	}
	id := SameID(at, "x.d", "hello")
	e := Entry{ID: id, Node: "x.d", At: at, By: "prog", Form: "note", Fields: map[string]string{"note": "hello"}, Sets: map[string]string{"said": "hello"}}
	if ok, err := tr.Append(e); !ok || err != nil {
		t.Fatalf("add: %v %v", ok, err)
	}
	if ok, err := tr.Append(e); ok || err != nil {
		t.Fatalf("the same event twice: %v %v", ok, err)
	}
	if n := len(tr.Entries("x.d")); n != 2 || tr.State("x.d")["said"] != "hello" {
		t.Fatalf("%d entries, state %v", n, tr.State("x.d"))
	}
	if _, err := tr.Append(Entry{Node: "x.nope.y", At: at, Kind: "item"}); err == nil {
		t.Fatal("a name made with no parent")
	}
	if n, _ := tr.Node("x.d"); n.Title != "Dee" {
		t.Fatalf("node: %+v", n)
	}
}
