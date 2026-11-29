package main

// The index: a copy of every entry in SQLite, with full-text search, so a
// search of any name and everything under it is fast. It holds nothing the
// entries don't: delete it and it's built again from them.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type Index struct{ db *sql.DB }

const schema = `
CREATE TABLE entries (
  id TEXT PRIMARY KEY,
  node TEXT NOT NULL,
  at INTEGER NOT NULL,
  by TEXT NOT NULL,
  from_node TEXT NOT NULL,
  form TEXT NOT NULL,
  entry TEXT NOT NULL
);
CREATE INDEX entries_node ON entries(node, at);
CREATE INDEX entries_at ON entries(at);
CREATE INDEX entries_form ON entries(form, at);
CREATE VIRTUAL TABLE words USING fts5(text, tokenize = 'unicode61 remove_diacritics 2');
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
	ix := &Index{db: db}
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
	return ix, n, tx.Commit()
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
	b, _ := json.Marshal(e)
	r, err := x.Exec(`INSERT INTO entries (id, node, at, by, from_node, form, entry) VALUES (?,?,?,?,?,?,?)`,
		e.ID, e.Node, e.At.UnixMilli(), e.By, e.From, e.Form, string(b))
	if err != nil {
		return err
	}
	id, _ := r.LastInsertId()
	_, err = x.Exec(`INSERT INTO words (rowid, text) VALUES (?, ?)`, id, text(e))
	return err
}

// Add puts a new entry in the index.
func (ix *Index) Add(e Entry) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	if err := add(tx, e); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Query is a search: words, under a name (that name and everything below
// it; "" for all), and optionally a form, a person and a time range.
type Query struct {
	Words  string
	Under  string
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
		where = append(where, "(e.node = ? OR (e.node >= ? AND e.node < ?))")
		args = append(args, q.Under, q.Under+".", q.Under+"/")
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
	rows, err := ix.db.Query("SELECT e.entry FROM "+from+w+" ORDER BY e.at DESC LIMIT ?", append(args, q.Limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var s string
		var e Entry
		if rows.Scan(&s) == nil && json.Unmarshal([]byte(s), &e) == nil {
			out = append(out, e)
		}
	}
	return out, total, rows.Err()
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
	rows, err := ix.db.Query(`SELECT form, max(json_extract(entry, '$.form_title')) FROM entries GROUP BY form`)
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
