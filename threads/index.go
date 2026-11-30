package threads

// The index: where every entry is, by name, time, form and person, and
// its words, in SQLite with full-text search, so a search of any name and
// everything under it is fast. It keeps no copy of the entries: the ones
// a search finds are read from their threads. It holds nothing the
// entries don't: delete it and it's built again from them.

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type Index struct {
	db *sql.DB
	t  *Tree // where the entries a search finds are read from
}

const schema = `
-- no copy of the entry: it's read from the node's thread by id
CREATE TABLE entries (
  id TEXT NOT NULL,
  node TEXT NOT NULL,
  at INTEGER NOT NULL,
  by TEXT NOT NULL,
  form TEXT NOT NULL
);
CREATE INDEX entries_node ON entries(node, at);
CREATE INDEX entries_at ON entries(at);
CREATE INDEX entries_form ON entries(form, at);
-- every name that has a kind, and its status now: for counts up the tree
CREATE TABLE nodes (name TEXT PRIMARY KEY, kind TEXT NOT NULL, status TEXT NOT NULL DEFAULT '');
CREATE INDEX nodes_kind ON nodes(kind, status);
-- numbers to add up the tree (costs, quantities), copies left out
CREATE TABLE nums (node TEXT NOT NULL, title TEXT NOT NULL, value REAL NOT NULL);
CREATE INDEX nums_node ON nums(node);
-- the forms used, with their titles
CREATE TABLE forms (form TEXT PRIMARY KEY, title TEXT NOT NULL) WITHOUT ROWID;
-- contentless: the words point at entries, and the text isn't kept
CREATE VIRTUAL TABLE words USING fts5(text, content = '', tokenize = 'unicode61 remove_diacritics 2');
`

// Build makes the index at path afresh from every entry in the tree.
func Build(path string, t *Tree) (*Index, int, error) {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		os.Remove(p)
	}
	db, err := sql.Open("sqlite3", "file:"+path+"?_pragma=journal_mode(wal)&_pragma=synchronous(normal)")
	if err != nil {
		return nil, 0, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, 0, err
	}
	ix := &Index{db: db, t: t}
	tx, err := db.Begin()
	if err != nil {
		return nil, 0, err
	}
	n := 0
	err = t.Walk(func(e Entry) error {
		n++
		return add(tx, e)
	})
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	// The build went through the write-ahead log: fold it into the
	// database now, or it stays as big as the index until the next build.
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return nil, 0, err
	}
	return ix, n, nil
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

// text is what's searched for an entry: the form, who, where, and every
// field.
func text(e Entry) string {
	parts := []string{e.FormTitle, e.Form, e.By, e.Node, e.From}
	for k, v := range e.Fields {
		parts = append(parts, k, v)
	}
	for _, v := range e.Sets {
		parts = append(parts, v)
	}
	return strings.Join(parts, " ")
}

func add(x execer, e Entry) error {
	r, err := x.Exec(`INSERT INTO entries (id, node, at, by, form) VALUES (?,?,?,?,?)`,
		e.ID, e.Node, e.At.UnixMilli(), e.By, e.Form)
	if err != nil {
		return err
	}
	if _, err := x.Exec(`INSERT OR IGNORE INTO forms (form, title) VALUES (?, ?)`, e.Form, e.FormTitle); err != nil {
		return err
	}
	id, _ := r.LastInsertId()
	if _, err = x.Exec(`INSERT INTO words (rowid, text) VALUES (?, ?)`, id, text(e)); err != nil {
		return err
	}
	if e.Kind != "" {
		if _, err := x.Exec(`INSERT OR REPLACE INTO nodes (name, kind) VALUES (?, ?)`, e.Node, e.Kind); err != nil {
			return err
		}
	}
	if st, ok := e.Sets["status"]; ok && e.Link == "" {
		if _, err := x.Exec(`UPDATE nodes SET status = ? WHERE name = ?`, st, e.Node); err != nil {
			return err
		}
	}
	for title, v := range e.Totals {
		if _, err := x.Exec(`INSERT INTO nums (node, title, value) VALUES (?, ?, ?)`, e.Node, title, v); err != nil {
			return err
		}
	}
	return nil
}

// Add puts new entries in the index, together.
func (ix *Index) Add(es ...Entry) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	for _, e := range es {
		if err := add(tx, e); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// under is the SQL for a column being a name or anything below it.
func under(col, name string) (string, []any) {
	if name == "" {
		return "1", nil
	}
	return "(" + col + " = ? OR (" + col + " >= ? AND " + col + " < ?))", []any{name, name + ".", name + "/"}
}

// Totals adds up the numbers of every entry at a name and below it.
func (ix *Index) Totals(name string) map[string]float64 {
	out := map[string]float64{}
	w, args := under("node", name)
	rows, err := ix.db.Query(`SELECT title, sum(value) FROM nums WHERE `+w+` GROUP BY title`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		var v float64
		if rows.Scan(&t, &v) == nil {
			out[t] = v
		}
	}
	return out
}

// Count is how many names of a kind are in a status, below a name.
type Count struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	N      int    `json:"n"`
}

// Counts counts the names below a name (not itself) by kind and status.
func (ix *Index) Counts(name string) []Count {
	w, args := "1", []any(nil)
	if name != "" {
		w, args = "(name >= ? AND name < ?)", []any{name + ".", name + "/"}
	}
	rows, err := ix.db.Query(`SELECT kind, status, count(*) FROM nodes WHERE `+w+` GROUP BY kind, status ORDER BY kind, status`, args...)
	out := []Count{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c Count
		if rows.Scan(&c.Kind, &c.Status, &c.N) == nil {
			out = append(out, c)
		}
	}
	return out
}

// Query is a search: words, under a name (that name and everything below
// it; "" for all), and optionally a form, a person and a time range.
type Query struct {
	Words  string
	Under  string
	Within []string // or: any of these names and everything under them
	Form   string
	By     string
	Since  time.Time
	Before time.Time
	Limit  int
}

// match makes the words into an FTS query: every word typed must be
// there, the last part as the start of a word. A word with - or . in it
// (p-2990, x.y.z3) is kept whole, as the words in it next to each other.
func match(words string) string {
	var out []string
	for _, w := range strings.Fields(words) {
		w = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return ' '
		}, w)
		if w = strings.Join(strings.Fields(w), " "); w != "" {
			out = append(out, `"`+w+`"*`)
		}
	}
	return strings.Join(out, " ")
}

// Search gives the newest matching entries, at most q.Limit, and how many
// match in all.
func (ix *Index) Search(q Query) ([]Entry, int, error) {
	from := "entries e"
	var where []string
	var args []any
	if m := match(q.Words); m != "" {
		from += " JOIN words w ON w.rowid = e.rowid"
		where = append(where, "words MATCH ?")
		args = append(args, m)
	}
	if q.Under != "" {
		// the name itself, and every name under it: "x.y" is followed by
		// "x.y." ... "x.y/" in sort order, so the index on node finds them.
		w, a := under("e.node", q.Under)
		where = append(where, w)
		args = append(args, a...)
	} else if len(q.Within) > 0 {
		var ors []string
		for _, n := range q.Within {
			w, a := under("e.node", n)
			ors = append(ors, w)
			args = append(args, a...)
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	if q.Form != "" {
		where = append(where, "e.form = ?")
		args = append(args, q.Form)
	}
	if q.By != "" {
		where = append(where, "e.by = ?")
		args = append(args, q.By)
	}
	if !q.Since.IsZero() {
		where = append(where, "e.at >= ?")
		args = append(args, q.Since.UnixMilli())
	}
	if !q.Before.IsZero() {
		where = append(where, "e.at < ?")
		args = append(args, q.Before.UnixMilli())
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := ix.db.QueryRow("SELECT count(*) FROM "+from+w, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("search: %w", err)
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	rows, err := ix.db.Query("SELECT e.node, e.id FROM "+from+w+" ORDER BY e.at DESC LIMIT ?", append(args, q.Limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("search: %w", err)
	}
	type hit struct{ node, id string }
	var hits []hit
	for rows.Next() {
		var h hit
		if rows.Scan(&h.node, &h.id) == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	// Each name's thread read once, however many of its entries were found.
	threads := map[string]map[string]Entry{}
	var out []Entry
	for _, h := range hits {
		th := threads[h.node]
		if th == nil {
			th = map[string]Entry{}
			for _, e := range ix.t.Entries(h.node) {
				th[e.ID] = e
			}
			threads[h.node] = th
		}
		if e, ok := th[h.id]; ok {
			out = append(out, e)
		}
	}
	return out, total, nil
}

// Count is how many entries are indexed.
func (ix *Index) Count() int {
	var n int
	ix.db.QueryRow("SELECT count(*) FROM entries").Scan(&n)
	return n
}

// Forms are the forms entries have been made with, by name, with titles.
func (ix *Index) Forms() map[string]string {
	out := map[string]string{}
	rows, err := ix.db.Query(`SELECT form, title FROM forms`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n, t string
		if rows.Scan(&n, &t) == nil {
			out[n] = t
		}
	}
	return out
}

func (ix *Index) Close() error { return ix.db.Close() }

// Checkpoint folds the write-ahead log into the index file, so its size
// on disk is the index's own.
func (ix *Index) Checkpoint() error {
	_, err := ix.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}
