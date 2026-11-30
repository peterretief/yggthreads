package threads

// Keeping the threads in yggstore: the box keeps its readable threads and
// index, for speed and for working offline, and yggstore keeps the lasting
// copy, encrypted and split across the group's machines. A box that's new
// or wiped gets the threads back from there (yggthreads restore).
//
//	_outbox/x.jsonl     entries made at x (and under it) since the last batch
//	_outbox/x.N.batch   a batch being stored; left for next time if it fails
//	_kept/x/N.ystub     a stored batch's stub, from `yggstore put`: where its
//	                    parts are, and the key that opens them
//	_kept/_remove/      merged-away batches still to be removed from the
//	                    machines (`yggstore rm`), retried until they are
//
// Every entry goes to the outbox before its thread, so one in a thread is
// never missed; a batch stored twice does no harm, as entries are told
// apart by ID. About every minute, each top name's outbox is stored as one
// batch. Past MaxBatches a top name's batches are merged into one, so a
// restore fetches a few items, not one for every minute that had work.
//
// The stubs are the keys: whoever has them and the group's machines can
// read the entries. They are small; keep _kept safe (a copy off the box).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	outboxDir = "_outbox"
	keptDir   = "_kept"
	removeDir = "_remove"
)

// Keeper stores a tree's entries in yggstore, through the yggstore program.
type Keeper struct {
	T          *Tree
	Bin        string // the yggstore program
	Peers      string // the group's peer list, for put
	MaxBatches int    // a top name's batches before they're merged
	Log        func(format string, args ...any)

	mu      sync.Mutex // one Seal at a time
	lastAt  time.Time
	lastErr string
}

func (k *Keeper) logf(format string, args ...any) {
	if k.Log != nil {
		k.Log(format, args...)
	}
}

// yggstore runs the yggstore program and gives what it said if it failed.
func (k *Keeper) yggstore(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, k.Bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return fmt.Errorf("yggstore %s: %v: %s", args[0], err, lines[len(lines)-1])
	}
	return nil
}

// Start keeps the tree from now on: every entry goes to the outbox, and a
// top name never kept before has all it holds put in its outbox, so its
// first batch is all of it.
func (k *Keeper) Start() error {
	t := k.T
	for _, d := range []string{filepath.Join(t.Root, outboxDir), filepath.Join(t.Root, keptDir, removeDir)} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.outbox = true
	es, _ := os.ReadDir(t.Root)
	for _, e := range es {
		top := e.Name()
		if !e.IsDir() || !labelRE.MatchString(top) {
			continue
		}
		if _, err := os.Stat(filepath.Join(t.Root, keptDir, top)); err == nil {
			continue
		}
		if has, _ := filepath.Glob(filepath.Join(t.Root, outboxDir, top+".*")); len(has) > 0 {
			continue
		}
		var all []Entry
		var walk func(name string)
		walk = func(name string) {
			all = append(all, t.Entries(name)...)
			for _, c := range t.Children(name) {
				walk(Child(name, c))
			}
		}
		walk(top)
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		for _, e := range all {
			if err := t.toOutbox(e); err != nil {
				return err
			}
		}
		k.logf("keeping %s: its %d entries go in its first batch", top, len(all))
	}
	return nil
}

// toOutbox adds an entry to its top name's outbox. t.mu is held.
func (t *Tree) toOutbox(e Entry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return appendLine(filepath.Join(t.Root, outboxDir, Top(e.Node)+".jsonl"), b)
}

// Seal stores each top name's outbox as a batch, and merges a top name's
// batches once there are too many.
func (k *Keeper) Seal(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	t := k.T
	ob := filepath.Join(t.Root, outboxDir)
	// New entries go to a fresh outbox while this one is stored.
	t.mu.Lock()
	es, _ := os.ReadDir(ob)
	for _, e := range es {
		if top, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok {
			os.Rename(filepath.Join(ob, e.Name()), filepath.Join(ob, fmt.Sprintf("%s.%d.batch", top, time.Now().UnixNano())))
		}
	}
	t.mu.Unlock()

	var errs []error
	batches, _ := filepath.Glob(filepath.Join(ob, "*.batch"))
	sort.Strings(batches) // oldest first, as their names hold the time
	tops := map[string]bool{}
	for _, b := range batches {
		top, n, _ := strings.Cut(strings.TrimSuffix(filepath.Base(b), ".batch"), ".")
		if err := k.put(ctx, b, top, n); err != nil {
			errs = append(errs, err)
			break // the machines are likely unreachable: try again next time
		}
		tops[top] = true
		os.Remove(b)
	}
	for top := range tops {
		if stubs := k.stubs(top); len(stubs) > k.MaxBatches {
			if err := k.merge(ctx, top, stubs); err != nil {
				errs = append(errs, err)
			}
		}
	}
	// Merged-away batches: their parts are removed from the machines.
	gone, _ := filepath.Glob(filepath.Join(t.Root, keptDir, removeDir, "*.ystub"))
	for _, s := range gone {
		if err := k.yggstore(ctx, "rm", s); err != nil {
			k.logf("removing a merged batch: %v (tried again next time)", err)
		}
	}
	err := errors.Join(errs...)
	k.lastAt = time.Now()
	k.lastErr = ""
	if err != nil {
		k.lastErr = err.Error()
	}
	return err
}

// put stores a file as a batch of top's, its stub kept as _kept/top/n.ystub.
func (k *Keeper) put(ctx context.Context, path, top, n string) error {
	stub := path + ".ystub"
	os.Remove(stub) // from a put that failed partway: put won't overwrite it
	os.Remove(challenges(stub))
	if err := k.yggstore(ctx, "put", "-peers", k.Peers, path); err != nil {
		return err
	}
	dir := filepath.Join(k.T.Root, keptDir, top)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	to := filepath.Join(dir, n+".ystub")
	os.Rename(challenges(stub), challenges(to))
	if err := os.Rename(stub, to); err != nil {
		return err
	}
	if fi, err := os.Stat(path); err == nil {
		k.logf("kept %s: a batch of %d bytes", top, fi.Size())
	}
	return nil
}

// challenges is where yggstore keeps a stub's challenges: beside it,
// hidden (yggstore's files.ChallengesPath).
func challenges(stub string) string {
	return filepath.Join(filepath.Dir(stub), "."+filepath.Base(stub)+".challenges.json")
}

// stubs are a top name's stored batches, oldest first.
func (k *Keeper) stubs(top string) []string {
	s, _ := filepath.Glob(filepath.Join(k.T.Root, keptDir, top, "*.ystub"))
	sort.Strings(s)
	return s
}

// merge stores a top name's batches as one, then removes the old ones.
// The new one is kept before any old one goes, so a stop partway loses
// nothing: at worst an entry is in two batches, and read once.
func (k *Keeper) merge(ctx context.Context, top string, stubs []string) error {
	var all []Entry
	for _, s := range stubs {
		es, err := k.fetch(ctx, s)
		if err != nil {
			return fmt.Errorf("merging %s: %w", top, err)
		}
		all = append(all, es...)
	}
	all = dedupe(all)
	n := strconv.FormatInt(time.Now().UnixNano(), 10)
	path := filepath.Join(k.T.Root, outboxDir, top+"."+n+".merged")
	var buf bytes.Buffer
	for _, e := range all {
		b, _ := json.Marshal(e)
		buf.Write(append(b, '\n'))
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o640); err != nil {
		return err
	}
	defer os.Remove(path)
	if err := k.put(ctx, path, top, n); err != nil {
		return err
	}
	rm := filepath.Join(k.T.Root, keptDir, removeDir)
	for _, s := range stubs {
		to := filepath.Join(rm, top+"."+filepath.Base(s))
		os.Rename(challenges(s), challenges(to))
		os.Rename(s, to)
	}
	k.logf("merged %s: %d batches into one of %d entries", top, len(stubs), len(all))
	return nil
}

// fetch gets a batch back from yggstore.
func (k *Keeper) fetch(ctx context.Context, stub string) ([]Entry, error) {
	tmp, err := os.MkdirTemp("", "yggthreads-get")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "batch")
	if err := k.yggstore(ctx, "get", "-o", out, stub); err != nil {
		return nil, err
	}
	return readLines(out)
}

// readLines reads a file of entries, one a line; a line cut short is
// left out.
func readLines(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ID != "" {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

func dedupe(es []Entry) []Entry {
	sort.SliceStable(es, func(i, j int) bool { return es[i].ID < es[j].ID })
	out := es[:0]
	for i, e := range es {
		if i == 0 || e.ID != es[i-1].ID {
			out = append(out, e)
		}
	}
	return out
}

// Restore gets every kept batch back from yggstore, and what's still in
// the outbox, and puts each entry the tree doesn't have into its thread.
// It gives how many entries were new.
func (k *Keeper) Restore(ctx context.Context) (int, error) {
	t := k.T
	if err := t.Walk(func(Entry) error { return nil }); err != nil { // what's here already
		return 0, err
	}
	var all []Entry
	tops, _ := os.ReadDir(filepath.Join(t.Root, keptDir))
	for _, d := range tops {
		if !d.IsDir() || d.Name() == removeDir {
			continue
		}
		for _, s := range k.stubs(d.Name()) {
			es, err := k.fetch(ctx, s)
			if err != nil {
				return 0, fmt.Errorf("%s: %w", s, err)
			}
			all = append(all, es...)
		}
	}
	waiting, _ := filepath.Glob(filepath.Join(t.Root, outboxDir, "*"))
	for _, w := range waiting {
		if es, err := readLines(w); err == nil {
			all = append(all, es...)
		}
	}
	fresh, err := t.Take(dedupe(all))
	return len(fresh), err
}

// KeepStatus is how the keeping is going, for the page.
type KeepStatus struct {
	On      bool   `json:"on"`
	Batches int    `json:"batches"` // stored in yggstore
	Waiting int    `json:"waiting"` // entries not stored yet
	Last    string `json:"last,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (k *Keeper) Status() KeepStatus {
	if k == nil {
		return KeepStatus{}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	s := KeepStatus{On: true, Error: k.lastErr}
	if !k.lastAt.IsZero() {
		s.Last = k.lastAt.Format(time.RFC3339)
	}
	all, _ := filepath.Glob(filepath.Join(k.T.Root, keptDir, "*", "*.ystub"))
	for _, a := range all {
		if filepath.Base(filepath.Dir(a)) != removeDir {
			s.Batches++
		}
	}
	waiting, _ := filepath.Glob(filepath.Join(k.T.Root, outboxDir, "*"))
	for _, w := range waiting {
		if b, err := os.ReadFile(w); err == nil {
			s.Waiting += bytes.Count(b, []byte{'\n'})
		}
	}
	return s
}

// Run stores the outbox every so often until ctx ends, then once more.
func (k *Keeper) Run(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if err := k.Seal(final); err != nil {
				k.logf("keeping on the way out: %v", err)
			}
			cancel()
			return
		case <-tick.C:
			if err := k.Seal(ctx); err != nil {
				k.logf("keeping: %v (tried again next time)", err)
			}
		}
	}
}

// appendLine adds a line to the end of a file, as one write, starting on a
// fresh line if the last one was cut short.
func appendLine(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o640)
	if err != nil {
		return err
	}
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		last := []byte{'\n'}
		f.ReadAt(last, fi.Size()-1)
		if last[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	_, err = f.Write(append(b, '\n'))
	if err2 := f.Close(); err == nil {
		err = err2
	}
	return err
}
