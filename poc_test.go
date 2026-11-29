package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHospital(t *testing.T) {
	dir := t.TempDir()
	tr := &Tree{Root: filepath.Join(dir, "tree")}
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
	if _, err := tr.Submit("x.y.z1", "admit", "p-5000", map[string]string{"patient": "A", "reason": "b"}, "me", now); err == nil {
		t.Fatal("second patient admitted to an occupied bed")
	}
	if _, err := tr.Submit("x.y.z1", "procedure", "p-1001", map[string]string{"procedure": "ECG"}, "me", now); err == nil {
		t.Fatal("procedure for a discharged patient")
	}
	if _, err := tr.Submit("x.y", "add-bed", "z1.bad", map[string]string{"bed": "x"}, "me", now); err == nil {
		t.Fatal("label with a dot taken")
	}
	e, err := tr.Submit("x.y", "add-bed", "z20", map[string]string{"bed": "Bed 20"}, "me", now)
	if err != nil {
		t.Fatal(err)
	}
	ix.Add(e)
	e, err = tr.Submit("x.y.z20", "admit", "p-5000", map[string]string{"patient": "Zanele Quux", "reason": "Sprained ankle"}, "me", now)
	if err != nil {
		t.Fatal(err)
	}
	ix.Add(e)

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
