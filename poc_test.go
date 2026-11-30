package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testTree(t *testing.T, dir string) *Tree {
	t.Helper()
	apps, err := LoadApps("apps")
	if err != nil {
		t.Fatal(err)
	}
	return &Tree{Root: filepath.Join(dir, "tree"), Apps: apps}
}

func TestHospital(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	n, err := Seed(tr, 40)
	if err != nil || n < 40*4 {
		t.Fatalf("seed: %d %v", n, err)
	}
	ix, built, err := Build(filepath.Join(dir, "ix.sqlite"), tr)
	if err != nil || built != n {
		t.Fatalf("index: %d of %d, %v", built, n, err)
	}
	defer ix.Close()

	// One patient a bed; procedures only while admitted.
	now := time.Now()
	if _, err := tr.Submit("x.y.z1", "admit", "p-5000", map[string]string{"patient": "A", "reason": "b"}, "Nurse Adams", now); err == nil {
		t.Fatal("second patient admitted to an occupied bed")
	}
	if _, err := tr.Submit("x.y.z1", "procedure", "p-1001", map[string]string{"procedure": "ECG"}, "Nurse Adams", now); err == nil {
		t.Fatal("procedure for a discharged patient")
	}
	if _, err := tr.Submit("x.y", "add-bed", "z1.bad", map[string]string{"bed": "x"}, "Admin Pillay", now); err == nil {
		t.Fatal("label with a dot taken")
	}
	e, err := tr.Submit("x.y", "add-bed", "z20", map[string]string{"bed": "Bed 20"}, "Admin Pillay", now)
	if err != nil {
		t.Fatal(err)
	}
	ix.Add(e...)
	e, err = tr.Submit("x.y.z20", "admit", "p-5000", map[string]string{"patient": "Zanele Quux", "reason": "Sprained ankle"}, "Dr Govender", now)
	if err != nil {
		t.Fatal(err)
	}
	ix.Add(e...)

	// Searches: a name and everything under it, but not a name that only
	// starts the same (x.y.z2 is not under x.y.z20, nor the other way).
	for _, c := range []struct {
		q    Query
		want int
	}{
		{Query{Words: "quux"}, 1},
		{Query{Words: "quux", Under: "x.y"}, 1},
		{Query{Words: "quux", Under: "x.y.z20"}, 1},
		{Query{Words: "quux", Under: "x.y.z2"}, 0},
		{Query{Words: "quux", Under: "x.w"}, 0},
		{Query{Words: "p-5000"}, 1},
		{Query{Under: "x.y.z20"}, 2},
	} {
		if _, total, err := ix.Search(c.q); err != nil || total != c.want {
			t.Errorf("%+v: %d, want %d (%v)", c.q, total, c.want, err)
		}
	}

	// The index is only a copy: built again, it has the same.
	ix2, again, err := Build(filepath.Join(dir, "ix2.sqlite"), tr)
	if err != nil || again != n+2 {
		t.Fatalf("rebuilt: %d, want %d (%v)", again, n+2, err)
	}
	ix2.Close()
	if tr.State("x.y.z20.p-5000")["status"] != "admitted" {
		t.Fatal("state not worked out again from the entries")
	}
}

func TestBuilding(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	n, err := SeedBuilding(tr, 1)
	if err != nil {
		t.Fatal(err)
	}
	ix, built, err := Build(filepath.Join(dir, "ix.sqlite"), tr)
	if err != nil || built != n {
		t.Fatalf("index: %d of %d, %v", built, n, err)
	}
	defer ix.Close()
	now := time.Now()
	unit := "bco.p1.a.f0.u1"
	sub := func(form, target string, f map[string]string) ([]Entry, error) {
		es, err := tr.Submit(unit, form, target, f, "Foreman Smith", now)
		if len(es) > 0 {
			ix.Add(es...)
		}
		return es, err
	}
	if _, err := sub("report-snag", "s-1", map[string]string{"what": "Door sticks", "severity": "Minor"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sub("fixed", "s-1", map[string]string{"notes": "x"}); err == nil {
		t.Fatal("fixed before assigned")
	}
	if _, err := sub("assign", "s-1", map[string]string{"subcontractor": "bco.p1"}); err == nil {
		t.Fatal("assigned to a project")
	}
	es, err := sub("assign", "s-1", map[string]string{"subcontractor": "bco.wood"})
	if err != nil || len(es) != 2 || es[1].Node != "bco.wood" || es[1].Link != unit+".s-1" || es[1].Sets != nil {
		t.Fatalf("assign: %+v %v", es, err)
	}
	if st := tr.State(unit + ".s-1"); st["status"] != "assigned" || st["assigned_to"] != "bco.wood" {
		t.Fatalf("state %v", st)
	}
	if st := tr.State("bco.wood"); len(st) != 1 || st["role:Oak Carpentry"] == "" {
		t.Fatalf("the copy changed the subcontractor's state: %v", st)
	}
	es, err = sub("fixed", "s-1", map[string]string{"notes": "Planed the door"})
	if err != nil || len(es) != 2 || es[1].Node != "bco.wood" {
		t.Fatalf("fixed: %+v %v", es, err)
	}
	if _, err := sub("reopen", "s-1", map[string]string{"reason": "Still sticks"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sub("assign", "s-1", map[string]string{"subcontractor": "bco.wood"}); err != nil {
		t.Fatal("reopened snag can't be assigned again:", err)
	}

	// Totals add up at every level; the copies aren't counted twice.
	es, err = tr.Submit("bco.p1.a.f0", "order", "u1", map[string]string{"item": "Glass", "quantity": "2", "cost": "1000.50"}, "QS Naidoo", now)
	if err != nil {
		t.Fatal(err)
	}
	before := ix.Totals("bco")["Cost (R)"]
	unitBefore := ix.Totals(unit)["Cost (R)"]
	ix.Add(es...)
	if d := ix.Totals("bco")["Cost (R)"] - before; d != 1000.5 {
		t.Fatalf("company total grew by %v", d)
	}
	if d := ix.Totals(unit)["Cost (R)"] - unitBefore; d != 1000.5 {
		t.Fatalf("unit total grew by %v", d)
	}
	open := 0
	for _, c := range ix.Counts("bco.p1.a.f0") {
		if c.Kind == "snag" && c.Status == "assigned" {
			open = c.N
		}
	}
	if open == 0 {
		t.Fatal("assigned snag not counted on its floor")
	}
	if _, total, _ := ix.Search(Query{Words: "planed", Under: "bco.wood"}); total != 1 {
		t.Fatalf("the subcontractor's queue: %d", total)
	}
}

func TestRoles(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	if _, err := Seed(tr, 20); err != nil {
		t.Fatal(err)
	}
	if _, err := SeedBuilding(tr, 1); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []struct {
		who, action, at string
		want            bool
	}{
		{"Admin Pillay", "process", "x.y", true},   // admin: everywhere
		{"Nurse Adams", "process", "x.y.z1", true}, // nurse: at beds
		{"Nurse Adams", "process", "x.y", false},   // not at wards
		{"Nurse Adams", "roles", "x", false},
		{"Nurse Adams", "read", "bco", false}, // another app
		{"Clerk Jacobs", "read", "x.y.z1", true},
		{"Clerk Jacobs", "read", "x.w", false}, // given at ward y only
		{"Clerk Jacobs", "process", "x.y.z1", false},
		{"Oak Carpentry", "read", "bco.wood", true}, // their own queue
		{"Oak Carpentry", "read", "bco.p1", false},
		{"QS Naidoo", "process", "bco.p1.a.f0", true},
		{"QS Naidoo", "process", "bco.p1.a.f0.u1", false},
		{"Somebody", "read", "x", false},
	} {
		if got := tr.Can(c.who, c.action, c.at); got != c.want {
			t.Errorf("%s %s at %s: %v", c.who, c.action, c.at, got)
		}
	}
	if _, err := tr.Submit("x.y", "add-bed", "z30", map[string]string{"bed": "B"}, "Nurse Adams", now); err == nil {
		t.Fatal("a nurse added a bed")
	}
	if _, err := tr.Submit("x.y", "give-role", "", map[string]string{"person": "Nurse Adams", "role": "admin"}, "Nurse Adams", now); err == nil {
		t.Fatal("a nurse made herself admin")
	}
	// A role given, then taken back.
	if _, err := tr.Submit("x.w", "give-role", "", map[string]string{"person": "Clerk Jacobs", "role": "viewer"}, "Admin Pillay", now); err != nil {
		t.Fatal(err)
	}
	if !tr.Can("Clerk Jacobs", "read", "x.w.z2") {
		t.Fatal("role given at x.w doesn't reach its beds")
	}
	if p := tr.Places("Clerk Jacobs"); len(p) != 2 {
		t.Fatalf("places %v", p)
	}
	if _, err := tr.Submit("x.w", "take-role", "", map[string]string{"person": "Clerk Jacobs"}, "Admin Pillay", now); err != nil {
		t.Fatal(err)
	}
	if tr.Can("Clerk Jacobs", "read", "x.w.z2") {
		t.Fatal("role taken back still reads")
	}
	// Roles come back the same from the entries.
	if _, _, err := Build(filepath.Join(dir, "ix.sqlite"), tr); err != nil {
		t.Fatal(err)
	}
	if tr.Can("Clerk Jacobs", "read", "x.w") || !tr.Can("Clerk Jacobs", "read", "x.y") {
		t.Fatal("roles not worked out again from the entries")
	}
}

func TestParseApp(t *testing.T) {
	for _, bad := range []string{
		"role a: read\ntop form f \"F\" -> new k\nkind k",                               // no app line
		"app a \"A\"\ntop form f \"F\" -> new k\nkind k",                                // no roles
		"app a \"A\"\nrole r: read\ntop form f \"F\" -> new nope",                       // unknown kind
		"app a \"A\"\nrole r: fly\ntop form f \"F\" -> new k\nkind k",                   // bad role
		"app a \"A\"\nrole r: read\ntop form f \"F\" -> new k\n  x \"X\": blob\nkind k", // bad type
		"app a \"A\"\nrole r: read\ntop form f \"F\" -> new k\n  x \"X\": text total\nkind k",
	} {
		if _, err := ParseApp(bad); err == nil {
			t.Errorf("taken: %q", bad)
		}
	}
	a, err := ParseApp("app a \"A\"\nrole r: process at k, read\ntop form f \"F\" -> new k\n  n \"N\": choice One | Two required\n  sets s = $n\nkind k\n  form g \"G\" -> here\n")
	if err != nil {
		t.Fatal(err)
	}
	f := a.Top[0]
	if f.Fields[0].Type != "choice" || len(f.Fields[0].Choices) != 2 || !f.Fields[0].Required || f.Sets["s"] != "$n" || a.Kinds["k"][0].Target != "self" {
		t.Fatalf("%+v", a)
	}
}

// A thread is one file a name: a line cut short is skipped and doesn't
// spoil the next, and an older entry added later still reads in order.
func TestThreadFile(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	if _, err := Seed(tr, 3); err != nil {
		t.Fatal(err)
	}
	name := "x.y.z1"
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
	es, err := tr.Submit("x.y", "add-bed", "z9", map[string]string{"bed": "Nine"}, "Admin Pillay", time.Now())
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
	if n, err := tr.Node("x.y.z9"); err != nil || n.Title != "Nine" || n.By != "Admin Pillay" || es[0].Node != "x.y.z9" {
		t.Fatalf("new name: %+v %v", n, err)
	}
}

func TestSigns(t *testing.T) {
	dir := t.TempDir()
	tr := testTree(t, dir)
	n, err := SeedSigns(tr, 10)
	if err != nil || n < 200 {
		t.Fatalf("seed: %d %v", n, err)
	}
	ix, built, err := Build(filepath.Join(dir, "ix.sqlite"), tr)
	if err != nil || built != n {
		t.Fatalf("index: %d of %d, %v", built, n, err)
	}
	defer ix.Close()
	now := time.Now()
	gate, p1 := "signs.greenfield.gate.board", "signs.northline.central.p1"
	msg := map[string]string{"message": "Test"}

	// A sign's user sends to their sign, and only theirs.
	if _, err := tr.Submit(gate, "send-here", "", msg, "Secretary Smith", now); err != nil {
		t.Fatal(err)
	}
	if st := tr.State(gate); st["status"] != "sent" || st["showing"] != "Test" {
		t.Fatalf("after sending: %v", st)
	}
	if _, err := tr.Submit(p1, "send-panel", "panel-1", msg, "Secretary Smith", now); err == nil {
		t.Fatal("the school's secretary sent to the station's sign")
	}
	// The site's box records what the sign answered.
	if _, err := tr.Submit(gate, "answer", "", map[string]string{"answer": "shown"}, "YggSign box Greenfield", now); err != nil {
		t.Fatal(err)
	}
	if tr.State(gate)["status"] != "shown" {
		t.Fatal("answer not kept")
	}
	if _, err := tr.Submit(p1+".panel-1", "answer", "", map[string]string{"answer": "shown"}, "YggSign box Greenfield", now); err == nil {
		t.Fatal("the school's box answered for the station's sign")
	}
	// A technician fixes faults, and doesn't send messages.
	if _, err := tr.Submit(gate, "send-here", "", msg, "Technician Mokoena", now); err == nil {
		t.Fatal("a technician sent a message")
	}
	if _, err := tr.Submit(gate, "report-fault", "f-9", map[string]string{"what": "Dark", "severity": "Dark"}, "Principal Naidoo", now); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Submit(gate+".f-9", "fixed", "", map[string]string{"notes": "x"}, "Technician Mokoena", now); err == nil {
		t.Fatal("fixed before it was assigned")
	}
	es, err := tr.Submit(gate, "assign", "f-9", map[string]string{"technician": "signs.tech-mokoena"}, "Signage admin Dlamini", now)
	if err != nil || len(es) != 2 || es[1].Node != "signs.tech-mokoena" {
		t.Fatalf("assign: %v %v", es, err)
	}
	if _, err := tr.Submit(gate+".f-9", "fixed", "", map[string]string{"notes": "New fuse"}, "Technician Mokoena", now); err != nil {
		t.Fatal(err)
	}
	// Routes come and go ("none" takes one away).
	if _, err := tr.Submit(gate, "add-route", "", map[string]string{"via": "ws"}, "Principal Naidoo", now); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Submit(gate, "remove-route", "", map[string]string{"via": "serial"}, "Principal Naidoo", now); err != nil {
		t.Fatal(err)
	}
	if st := tr.State(gate); st["route:ws"] != "on" || st["route:serial"] != "" {
		t.Fatalf("routes: %v", st)
	}
	// Searching one station's messages.
	if _, total, err := ix.Search(Query{Under: "signs.northline", Words: "harbour"}); err != nil || total == 0 {
		t.Fatalf("search: %d %v", total, err)
	}
	if _, total, _ := ix.Search(Query{Under: "signs.greenfield", Words: "harbour"}); total != 0 {
		t.Fatalf("the school's signs have %d train messages", total)
	}
}
