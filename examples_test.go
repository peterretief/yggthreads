package main

import (
	"testing"
	"time"

	"github.com/peterretief/yggthreads/threads"
)

func TestExamples(t *testing.T) {
	tr := testTree(t, t.TempDir())
	now := time.Now()
	total := 0
	for _, name := range Examples() {
		stored, err := readExample(name)
		if err != nil {
			t.Fatal(err)
		}
		n, err := LoadExample(tr, name, now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n != len(stored) {
			t.Fatalf("%s: took %d of %d entries", name, n, len(stored))
		}
		total += n
	}
	if len(Examples()) != 4 || total < 5000 {
		t.Fatalf("examples %v, %d entries", Examples(), total)
	}

	// The newest entry is today, and every entry moved by the same days.
	var newest time.Time
	var rent threads.Entry
	err := tr.Walk(func(e threads.Entry) error {
		if e.At.After(newest) {
			newest = e.At
		}
		if e.Form == "rent" && e.Link == "" && rent.ID == "" {
			rent = e
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	y1, m1, d1 := newest.In(now.Location()).Date()
	y2, m2, d2 := now.Date()
	if y1 != y2 || m1 != m2 || d1 != d2 {
		t.Fatalf("newest entry %v, not today", newest)
	}
	// A rental's due date moved with it: still the same time after.
	stored, _ := readExample("rental")
	for _, e := range stored {
		if e.ID[21:] != rent.ID[21:] {
			continue
		}
		was, _ := time.ParseInLocation(formTime, e.Fields["due"], time.Local)
		is, _ := time.ParseInLocation(formTime, rent.Fields["due"], time.Local)
		if was.Sub(e.At) != is.Sub(rent.At) {
			t.Fatalf("due %s after %v, was %s after %v", rent.Fields["due"], rent.At, e.Fields["due"], e.At)
		}
	}

	// The same example twice is refused, not taken in again.
	if _, err := LoadExample(tr, "rental", now); err == nil {
		t.Fatal("rental taken in twice")
	}
	if _, err := LoadExample(tr, "shop", now); err == nil {
		t.Fatal("an example there isn't")
	}
}
