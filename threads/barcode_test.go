package threads

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const labelled = `app shop "Shop"
role admin: process everywhere, read, give roles
top form start "Start" -> new shop
  title from name
  name "Name": text required
kind shop
  form add "Add" -> new item
    title from name
    code "Barcode": barcode required
    name "Name": text required
    sets status = in
kind item
  form lend "Lend" -> here
    only if status = in
    sets status = out
  form relabel "New label" -> here
    code "New barcode": barcode required
`

func TestBarcodes(t *testing.T) {
	a, err := ParseApp(labelled)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tr := &Tree{Root: filepath.Join(dir, "tree"), Apps: map[string]*App{a.Name: a}}
	now := time.Now()
	do := func(at, form, target string, f map[string]string) error {
		now = now.Add(time.Second)
		_, err := tr.Submit(at, form, target, f, "Ann", now)
		return err
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(do("", "start", "s", map[string]string{"name": "Shop"}))
	must(do("", "start", "t", map[string]string{"name": "Other shop"}))
	must(do("s", "add", "drill", map[string]string{"code": "A100", "name": "Drill"}))
	// Another shop may use the same code; this one may not.
	must(do("t", "add", "saw", map[string]string{"code": "A100", "name": "Saw"}))
	if err := do("s", "add", "saw", map[string]string{"code": "A100", "name": "Saw"}); err == nil || !strings.Contains(err.Error(), "s.drill") {
		t.Fatalf("same code twice in one shop: %v", err)
	}
	if err := do("s", "add", "saw", map[string]string{"code": "has space", "name": "Saw"}); err == nil {
		t.Fatal("a code with a space was taken")
	}
	if n, ok := tr.Find("s.anything", "A100"); !ok || n != "s.drill" {
		t.Fatalf("find A100 in s: %q %v", n, ok)
	}
	if n, _ := tr.Find("t", "A100"); n != "t.saw" {
		t.Fatalf("find A100 in t: %q", n)
	}
	// A new label replaces the old code, which is then free.
	must(do("s.drill", "relabel", "", map[string]string{"code": "B200"}))
	if _, ok := tr.Find("s", "A100"); ok {
		t.Fatal("old code still finds the drill")
	}
	if tr.Barcode("s.drill") != "B200" {
		t.Fatalf("drill's code %q", tr.Barcode("s.drill"))
	}
	must(do("s", "add", "saw", map[string]string{"code": "A100", "name": "Saw"}))
	// Read again from the files: the same.
	tr2 := &Tree{Root: tr.Root, Apps: tr.Apps}
	must(tr2.Walk(func(Entry) error { return nil }))
	if n, _ := tr2.Find("s", "B200"); n != "s.drill" {
		t.Fatalf("after reading again, B200 is %q", n)
	}
	if n, _ := tr2.Find("s", "A100"); n != "s.saw" {
		t.Fatalf("after reading again, A100 is %q", n)
	}
	if got := tr2.Labelled("s"); len(got) != 2 || got[0][0] != "s.drill" {
		t.Fatalf("labelled %v", got)
	}
	// What a scan can do at an item: its -> here forms.
	var names []string
	for _, f := range a.ScanForms() {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "lend,relabel" {
		t.Fatalf("scan forms %v", names)
	}
}

// The page greys out a form the server would refuse, for the same reason.
func TestBlocked(t *testing.T) {
	a, err := ParseApp(labelled)
	if err != nil {
		t.Fatal(err)
	}
	tr := &Tree{Root: filepath.Join(t.TempDir(), "tree"), Apps: map[string]*App{a.Name: a}}
	now := time.Now()
	do := func(at, form, target string, f map[string]string) error {
		now = now.Add(time.Second)
		_, err := tr.Submit(at, form, target, f, "Ann", now)
		return err
	}
	form := func(at, name string) Form {
		for _, f := range tr.Forms(at) {
			if f.Name == name {
				return f
			}
		}
		t.Fatalf("no form %s at %s", name, at)
		return Form{}
	}
	if err := do("", "start", "s", map[string]string{"name": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if err := do("s", "add", "drill", map[string]string{"code": "A1", "name": "Drill"}); err != nil {
		t.Fatal(err)
	}
	if why := tr.Blocked("s.drill", form("s.drill", "lend")); why != "" {
		t.Fatalf("lend an item that's in: blocked %q", why)
	}
	if err := do("s.drill", "lend", "", nil); err != nil {
		t.Fatal(err)
	}
	why := tr.Blocked("s.drill", form("s.drill", "lend"))
	if why != "Drill is out, not in" {
		t.Fatalf("lend an item that's out: %q", why)
	}
	if err := do("s.drill", "lend", "", nil); err == nil || err.Error() != why {
		t.Fatalf("the server should refuse with the same words: %v", err)
	}
	if why := tr.Blocked("s.drill", form("s.drill", "relabel")); why != "" {
		t.Fatalf("a form with no only if: blocked %q", why)
	}
}

func TestLabelFrom(t *testing.T) {
	for code, want := range map[string]string{"EH100177": "eh100177", "AB/12 3": "ab-12-3", "--x--": "x", "#": ""} {
		if got := LabelFrom(code); got != want {
			t.Errorf("LabelFrom(%q) = %q, want %q", code, got, want)
		}
	}
	a, err := ParseApp(labelled)
	if err != nil {
		t.Fatal(err)
	}
	tr := &Tree{Root: filepath.Join(t.TempDir(), "tree"), Apps: map[string]*App{a.Name: a}}
	if _, err := tr.Submit("", "start", "s", map[string]string{"name": "Shop"}, "Ann", time.Now()); err != nil {
		t.Fatal(err)
	}
	es, err := tr.Submit("s", "add", "", map[string]string{"code": "EH-1/77", "name": "Drill"}, "Ann", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if es[0].Node != "s.eh-1-77" {
		t.Fatalf("no name given: made %s, want s.eh-1-77", es[0].Node)
	}
}
