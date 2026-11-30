package main

// Measuring: the same work done by the threads backend here and by
// yggstore's log-and-replay store (internal/site, compare_test.go there),
// so the two can be compared on the same numbers.
//
//	yggthreads workload -patients 2000 -out work.jsonl
//	yggthreads bench -workload work.jsonl
//
// A workload is the hospital example's forms, in the order they were
// processed, each with the entries it made. Some are marked late: every
// entry about a few patients of ward w from the middle of the history, as
// if a box in that ward had them while it was cut off, and they arrive
// after everything else.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Work is one form processed.
type Work struct {
	By      string            `json:"by"`
	At      string            `json:"at"`
	Form    string            `json:"form"`
	Target  string            `json:"target"`
	Fields  map[string]string `json:"fields"`
	Time    time.Time         `json:"time"`
	Entries []threads.Entry   `json:"entries"`
	Late    bool              `json:"late,omitempty"`
}

// MakeWorkload runs the hospital example in a scratch folder and writes
// what it did to out.
func MakeWorkload(apps map[string]*threads.App, patients int, out string) error {
	dir, err := os.MkdirTemp("", "yggthreads-work")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var work []Work
	if _, err := seedHospital(&threads.Tree{Root: dir, Apps: apps}, patients, func(w Work) { work = append(work, w) }); err != nil {
		return err
	}
	// In the order it happened: the example writes a patient's whole stay
	// at once, which a log replayed by time would see as out of order.
	sort.SliceStable(work, func(i, j int) bool { return work[i].Time.Before(work[j].Time) })
	// Late: the patients admitted to ward w between 40% and 45% of the way.
	late := map[string]bool{}
	admits := 0
	for _, w := range work {
		if w.Form != "admit" {
			continue
		}
		if admits >= patients*40/100 && admits < patients*45/100 && strings.HasPrefix(w.At, "x.w.") {
			late[w.Entries[0].Node] = true
		}
		admits++
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	bw := bufio.NewWriter(f)
	enc := json.NewEncoder(bw)
	nLate := 0
	for _, w := range work {
		w.Late = late[w.Entries[0].Node]
		if w.Late {
			nLate++
		}
		if err := enc.Encode(w); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "%d forms processed, %d of them late (%d patients)\n", len(work), nLate, len(late))
	return bw.Flush()
}

func readWorkload(path string) ([]Work, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Work
	dec := json.NewDecoder(bufio.NewReader(f))
	for dec.More() {
		var w Work
		if err := dec.Decode(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// median runs f n times and gives the middle time.
func median(n int, f func()) time.Duration {
	ds := make([]time.Duration, n)
	for i := range ds {
		start := time.Now()
		f()
		ds[i] = time.Since(start)
	}
	slices.Sort(ds)
	return ds[n/2]
}

// diskUse is the bytes of the files under dir, and the bytes they take on
// disk (whole blocks).
func diskUse(dir string) (files, onDisk int64, count int) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			files += fi.Size()
			count++
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				onDisk += st.Blocks * 512
			}
		}
		return nil
	})
	return
}

// Bench does the workload with the threads backend and prints what it
// measured.
func Bench(apps map[string]*threads.App, path string) error {
	work, err := readWorkload(path)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "yggthreads-bench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	t := &threads.Tree{Root: filepath.Join(dir, "tree"), Apps: apps}
	os.MkdirAll(t.Root, 0o750)
	ix, _, err := threads.Build(filepath.Join(dir, "index.sqlite"), t)
	if err != nil {
		return err
	}
	defer ix.Close()

	row := func(what string, v any) { fmt.Printf("  %-46s %v\n", what, v) }
	fmt.Println("threads backend (yggthreads)")

	// 1. Writes, each readable at once: through the forms, with their rules.
	var late []threads.Entry
	n := 0
	start := time.Now()
	for _, w := range work {
		if w.Late {
			late = append(late, w.Entries...)
			continue
		}
		es, err := t.Submit(w.At, w.Form, w.Target, w.Fields, w.By, w.Time)
		if err != nil {
			return fmt.Errorf("%s %s %s: %w", w.At, w.Form, w.Target, err)
		}
		if err := ix.Add(es...); err != nil {
			return err
		}
		n += len(es)
	}
	took := time.Since(start)
	row("entries written (forms checked, readable at once)", n)
	row("  time", took.Round(time.Millisecond))
	row("  per entry", (took / time.Duration(n)).Round(time.Microsecond))

	// 2. The same questions, asked 51 times each.
	q := func(name string, f func()) { row(name, median(51, f).Round(time.Microsecond)) }
	fmt.Println("  queries (median of 51)")
	q("    20 newest entries in ward x.y", func() { ix.Search(threads.Query{Under: "x.y", Limit: 20}) })
	q("    word search 'bloods' in ward x.y", func() { ix.Search(threads.Query{Under: "x.y", Words: "bloods", Limit: 20}) })
	q("    who is in bed x.y.z3 now", func() { now(t, "x.y.z3") })
	q("    patients by status in the hospital", func() { ix.Counts("x") })

	// 3. A box back after time offline: its entries arrive late.
	start = time.Now()
	fresh, err := t.Take(late)
	if err == nil {
		err = ix.Add(fresh...)
	}
	if err != nil {
		return err
	}
	row(fmt.Sprintf("late entries taken in (%d, from the past)", len(fresh)), time.Since(start).Round(time.Microsecond))

	// 4. Cold start: everything worked out again from the entries.
	t2 := &threads.Tree{Root: t.Root, Apps: apps}
	start = time.Now()
	ix2, built, err := threads.Build(filepath.Join(dir, "index2.sqlite"), t2)
	if err != nil {
		return err
	}
	ix2.Close()
	row(fmt.Sprintf("rebuilt from all %d entries", built), time.Since(start).Round(time.Millisecond))
	// The rebuild must agree with the one that took the late entries.
	for _, name := range []string{"x.y.z3", "x.w.z3", "x.w.z5"} {
		a, b := now(t, name), now(t2, name)
		sort.Strings(a)
		sort.Strings(b)
		if !slices.Equal(a, b) {
			return fmt.Errorf("%s: %v after taking late entries, %v rebuilt", name, a, b)
		}
	}

	// 5. Size, and what a box for one ward needs.
	f, d, c := diskUse(t.Root)
	row("entries on disk: files, bytes, on disk", fmt.Sprintf("%d, %.1f MB, %.1f MB", c, mb(f), mb(d)))
	ix.Checkpoint()
	ixPath := filepath.Join(dir, "index.sqlite")
	row("index (SQLite, can be rebuilt)", fmt.Sprintf("%.1f MB", mb(fileSize(ixPath, ixPath+"-wal"))))
	ix2Path := filepath.Join(dir, "index2.sqlite")
	row("  as built from scratch", fmt.Sprintf("%.1f MB", mb(fileSize(ix2Path, ix2Path+"-wal"))))
	wf, wd, wc := diskUse(filepath.Join(t.Root, "x", "y"))
	row("one ward (x.y) alone: files, bytes, on disk", fmt.Sprintf("%d, %.1f MB, %.1f MB (%.0f%% of all)", wc, mb(wf), mb(wd), 100*float64(wf)/float64(f)))
	return nil
}

func mb(b int64) float64 { return float64(b) / (1 << 20) }

func fileSize(paths ...string) int64 {
	var n int64
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			n += fi.Size()
		}
	}
	return n
}
