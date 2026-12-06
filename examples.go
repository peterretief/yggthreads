package main

// The examples are threads, kept as they'd be in any tree: examples/NAME/
// holds the _thread.jsonl files of one example company or hospital. seed
// takes them into a tree as they are, moved forward in time so the newest
// entry is today: whole days, so times of day stay as they were, and the
// rentals due next week are still due next week.

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/peterretief/yggthreads/threads"
)

//go:embed all:examples
var exampleFiles embed.FS

// Examples are the examples there are, by name.
func Examples() []string {
	es, _ := fs.ReadDir(exampleFiles, "examples")
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// LoadExample takes example name into t, its newest entry moved to the
// day of now. A top name the tree has already is refused.
func LoadExample(t *threads.Tree, name string, now time.Time) (int, error) {
	if !slices.Contains(Examples(), name) {
		return 0, fmt.Errorf("no example %q: %s", name, strings.Join(Examples(), ", "))
	}
	es, err := readExample(name)
	if err != nil {
		return 0, err
	}
	if len(es) == 0 {
		return 0, fmt.Errorf("example %s has no entries", name)
	}
	for _, e := range es {
		if e.Kind != "" && !strings.Contains(e.Node, ".") && t.Exists(e.Node) {
			return 0, fmt.Errorf("example %s: %s is in the tree already", name, e.Node)
		}
	}
	shift := daysToToday(es, now)
	for i := range es {
		shiftEntry(&es[i], shift)
	}
	fresh, err := t.Take(es)
	return len(fresh), err
}

func readExample(name string) ([]threads.Entry, error) {
	var es []threads.Entry
	err := fs.WalkDir(exampleFiles, path.Join("examples", name), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "_thread.jsonl" {
			return err
		}
		b, err := exampleFiles.ReadFile(p)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for n := 1; sc.Scan(); n++ {
			var e threads.Entry
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				return fmt.Errorf("%s line %d: %w", p, n, err)
			}
			es = append(es, e)
		}
		return sc.Err()
	})
	return es, err
}

// daysToToday is how far forward the entries move: whole days, from the
// newest entry's day to now's.
func daysToToday(es []threads.Entry, now time.Time) time.Duration {
	newest := es[0].At
	for _, e := range es {
		if e.At.After(newest) {
			newest = e.At
		}
	}
	day := func(t time.Time) time.Time {
		t = t.In(now.Location())
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	}
	days := int(math.Round(day(now).Sub(day(newest)).Hours() / 24))
	return time.Duration(days) * 24 * time.Hour
}

var idTime = regexp.MustCompile(`^(\d{20})-`)

// formTime is how a form's time field is written (as Submit takes it).
const formTime = "2006-01-02T15:04"

// shiftEntry moves an entry by d: when it was, the time in its ID (so it
// sorts where it did), and any time a form's field held (a due date).
func shiftEntry(e *threads.Entry, d time.Duration) {
	e.At = e.At.Add(d)
	if m := idTime.FindStringSubmatch(e.ID); m != nil {
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			e.ID = fmt.Sprintf("%020d", n+int64(d)) + e.ID[len(m[1]):]
		}
	}
	for _, kv := range []map[string]string{e.Fields, e.Sets} {
		for k, v := range kv {
			if t, err := time.ParseInLocation(formTime, v, time.Local); err == nil {
				kv[k] = t.Add(d).Format(formTime)
			}
		}
	}
}
