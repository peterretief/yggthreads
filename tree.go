package main

// The tree: every name (x, x.y, x.y.z) is a folder, nested as the name is.
// A folder holds
//
//	_node.json    what the name is: its title, when and from where it was made
//	_forms/       the forms processed here, for this name's children
//	_entries/     its thread: one file per processed form, never changed
//
// Labels have no "_", so these never clash with a child. Everything a name
// is now (its state: admitted, discharged...) is worked out from its
// entries; nothing is ever edited in place.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Field is one box on a form.
type Field struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Type     string   `json:"type,omitempty"` // text (default), long, number, choice, time
	Required bool     `json:"required,omitempty"`
	Choices  []string `json:"choices,omitempty"`
}

// Form is processed at a name and writes an entry into one of its
// children: a new child (target "new"), or one already there ("child").
type Form struct {
	Name       string            `json:"name"`
	Title      string            `json:"title"`
	Target     string            `json:"target"`                  // "new" or "child"
	Label      string            `json:"label,omitempty"`         // what a child is called: ward, bed, patient
	TitleFrom  string            `json:"title_from,omitempty"`    // new: the field that names the child
	OnlyIf     map[string]string `json:"only_if,omitempty"`       // child: only for children in this state
	OneAtATime map[string]string `json:"one_at_a_time,omitempty"` // new: not while a child is in this state (one patient a bed)
	Fields     []Field           `json:"fields"`
	Sets       map[string]string `json:"sets,omitempty"`  // the child's state after
	Gives      []Form            `json:"gives,omitempty"` // new: the forms the new child gets
}

// Node is a name in the tree.
type Node struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	Kind    string    `json:"kind,omitempty"`
	Title   string    `json:"title"`
	Created time.Time `json:"created"`
	By      string    `json:"by,omitempty"`
	From    string    `json:"from,omitempty"`
}

// Entry is one processed form, in its target's thread.
type Entry struct {
	ID        string            `json:"id"`
	Node      string            `json:"node"` // whose thread it's in
	At        time.Time         `json:"at"`
	By        string            `json:"by"`
	From      string            `json:"from"` // where the form was processed
	Form      string            `json:"form"`
	FormTitle string            `json:"form_title"`
	Fields    map[string]string `json:"fields"`
	Sets      map[string]string `json:"sets,omitempty"`
}

// Tree is the folder the names live in. state holds each name's state,
// worked out from its entries when the tree is read, and kept up to date
// as entries are added.
type Tree struct {
	Root  string
	mu    sync.Mutex
	state map[string]map[string]string
}

func split(name string) []string {
	if name == "" {
		return nil
	}
	return strings.Split(name, ".")
}

func (t *Tree) dir(name string) string {
	return filepath.Join(append([]string{t.Root}, split(name)...)...)
}

// ValidName says whether name is "" (the top) or labels joined by dots.
func ValidName(name string) bool {
	for _, l := range split(name) {
		if !labelRE.MatchString(l) {
			return false
		}
	}
	return true
}

func child(parent, label string) string {
	if parent == "" {
		return label
	}
	return parent + "." + label
}

// Parent is the name one level up; "" for a top-level name.
func Parent(name string) string {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return ""
	}
	return name[:i]
}

// Exists says whether the name is in the tree.
func (t *Tree) Exists(name string) bool {
	if !ValidName(name) {
		return false
	}
	fi, err := os.Stat(t.dir(name))
	return err == nil && fi.IsDir()
}

// Node reads a name.
func (t *Tree) Node(name string) (Node, error) {
	if name == "" {
		return Node{Title: "Everything"}, nil
	}
	if !t.Exists(name) {
		return Node{}, fmt.Errorf("no %s", name)
	}
	var n Node
	b, err := os.ReadFile(filepath.Join(t.dir(name), "_node.json"))
	if err == nil {
		err = json.Unmarshal(b, &n)
	}
	n.Name = name
	return n, err
}

// Children are the labels one level down, sorted.
func (t *Tree) Children(name string) []string {
	es, _ := os.ReadDir(t.dir(name))
	var out []string
	for _, e := range es {
		if e.IsDir() && labelRE.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Forms are the forms processed at a name.
func (t *Tree) Forms(name string) []Form {
	d := filepath.Join(t.dir(name), "_forms")
	es, _ := os.ReadDir(d)
	var out []Form
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, e.Name()))
		var f Form
		if err == nil && json.Unmarshal(b, &f) == nil {
			out = append(out, f)
		}
	}
	return out
}

// Entries is a name's thread, oldest first.
func (t *Tree) Entries(name string) []Entry {
	d := filepath.Join(t.dir(name), "_entries")
	es, _ := os.ReadDir(d)
	var out []Entry
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, e.Name()))
		var en Entry
		if err == nil && json.Unmarshal(b, &en) == nil {
			out = append(out, en)
		}
	}
	return out // file names start with the time, so they're in order
}

// State is a name's state: the sets of its entries, oldest first.
func (t *Tree) State(name string) map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]string{}
	for k, v := range t.state[name] {
		out[k] = v
	}
	return out
}

func (t *Tree) apply(e Entry) {
	if t.state == nil {
		t.state = map[string]map[string]string{}
	}
	if len(e.Sets) == 0 {
		return
	}
	s := t.state[e.Node]
	if s == nil {
		s = map[string]string{}
		t.state[e.Node] = s
	}
	for k, v := range e.Sets {
		s[k] = v
	}
}

// Walk reads every entry in the tree, a name's oldest first, works out
// each name's state from them, and gives each to fn (for the index).
func (t *Tree) Walk(fn func(Entry) error) error {
	t.mu.Lock()
	t.state = map[string]map[string]string{}
	t.mu.Unlock()
	var walk func(name string) error
	walk = func(name string) error {
		for _, e := range t.Entries(name) {
			t.mu.Lock()
			t.apply(e)
			t.mu.Unlock()
			if err := fn(e); err != nil {
				return err
			}
		}
		for _, c := range t.Children(name) {
			if err := walk(child(name, c)); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("")
}

// AddForm puts a form at a name (the top, for the first level).
func (t *Tree) AddForm(name string, f Form) error {
	d := filepath.Join(t.dir(name), "_forms")
	if err := os.MkdirAll(d, 0o750); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	return os.WriteFile(filepath.Join(d, f.Name+".json"), append(b, '\n'), 0o640)
}

// Submit processes form at name `at` for its child `target` (a label,
// new or already there), and adds the entry to the child's thread.
func (t *Tree) Submit(at, formName, target string, fields map[string]string, by string, now time.Time) (Entry, error) {
	if at != "" && !t.Exists(at) {
		return Entry{}, fmt.Errorf("no %s", at)
	}
	var f *Form
	for _, x := range t.Forms(at) {
		if x.Name == formName {
			f = &x
			break
		}
	}
	if f == nil {
		return Entry{}, fmt.Errorf("no form %q at %s", formName, orTop(at))
	}
	clean := map[string]string{}
	for _, fd := range f.Fields {
		v := strings.TrimSpace(fields[fd.Name])
		if v == "" {
			if fd.Required {
				return Entry{}, fmt.Errorf("%s is needed", fd.Title)
			}
			continue
		}
		switch fd.Type {
		case "number":
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return Entry{}, fmt.Errorf("%s: a number, please", fd.Title)
			}
		case "choice":
			ok := false
			for _, c := range fd.Choices {
				ok = ok || c == v
			}
			if !ok {
				return Entry{}, fmt.Errorf("%s: pick one of %s", fd.Title, strings.Join(fd.Choices, ", "))
			}
		case "time":
			if _, err := time.ParseInLocation("2006-01-02T15:04", v, time.Local); err != nil {
				return Entry{}, fmt.Errorf("%s: a date and time, please", fd.Title)
			}
		}
		clean[fd.Name] = v
	}
	if strings.TrimSpace(by) == "" {
		return Entry{}, errors.New("say who you are")
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	label := strings.ToLower(strings.TrimSpace(target))
	if !labelRE.MatchString(label) {
		return Entry{}, fmt.Errorf("%q can't be a name: letters, digits and - only", target)
	}
	name := child(at, label)
	switch f.Target {
	case "new":
		if t.Exists(name) {
			return Entry{}, fmt.Errorf("%s is there already", name)
		}
		for _, c := range t.Children(at) {
			for k, v := range f.OneAtATime {
				if v != "" && t.state[child(at, c)][k] == v {
					return Entry{}, fmt.Errorf("%s is %s here already: one at a time", child(at, c), v)
				}
			}
		}
		title := clean[f.TitleFrom]
		if title == "" {
			title = target
		}
		if err := os.MkdirAll(filepath.Join(t.dir(name), "_entries"), 0o750); err != nil {
			return Entry{}, err
		}
		b, _ := json.MarshalIndent(Node{Label: label, Kind: f.Label, Title: title, Created: now.UTC(), By: by, From: at}, "", "  ")
		if err := os.WriteFile(filepath.Join(t.dir(name), "_node.json"), append(b, '\n'), 0o640); err != nil {
			return Entry{}, err
		}
		for _, g := range f.Gives {
			if err := t.AddForm(name, g); err != nil {
				return Entry{}, err
			}
		}
	case "child":
		if !t.Exists(name) {
			return Entry{}, fmt.Errorf("no %s", name)
		}
		for k, v := range f.OnlyIf {
			if t.state[name][k] != v {
				return Entry{}, fmt.Errorf("%s isn't %s", name, v)
			}
		}
	default:
		return Entry{}, fmt.Errorf("form %q: target %q", f.Name, f.Target)
	}

	r := make([]byte, 4)
	rand.Read(r)
	e := Entry{
		ID: fmt.Sprintf("%020d-%s", now.UnixNano(), hex.EncodeToString(r)), Node: name, At: now.UTC(),
		By: by, From: at, Form: f.Name, FormTitle: f.Title, Fields: clean, Sets: f.Sets,
	}
	d := filepath.Join(t.dir(name), "_entries")
	if err := os.MkdirAll(d, 0o750); err != nil {
		return Entry{}, err
	}
	b, _ := json.MarshalIndent(e, "", "  ")
	tmp := filepath.Join(d, "."+e.ID)
	if err := os.WriteFile(tmp, append(b, '\n'), 0o440); err != nil {
		return Entry{}, err
	}
	if err := os.Rename(tmp, filepath.Join(d, e.ID+".json")); err != nil {
		return Entry{}, err
	}
	t.apply(e)
	return e, nil
}

func orTop(name string) string {
	if name == "" {
		return "the top"
	}
	return name
}
