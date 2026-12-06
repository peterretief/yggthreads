package threads

// The tree: every name (x, x.y, x.y.z) is a folder, nested as the name is.
// A folder holds
//
//	_thread.jsonl its thread: one line per processed form, only ever
//	              added to, never changed. The first is the entry that
//	              made the name: its app (top names), kind and title,
//	              when, by whom and from where.
//
// Labels have no "_", so this never clashes with a child. What a name is now
// (its state: admitted, discharged, who has which role there) is worked out
// from its entries; nothing is ever edited in place. The forms come from
// the apps (forms.go), by the name's kind.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	Type     string   `json:"type,omitempty"` // text, long, number, choice, time, ref, barcode
	Required bool     `json:"required,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Total    bool     `json:"total,omitempty"` // number: added up the tree (costs, quantities)
	Kind     string   `json:"kind,omitempty"`  // ref: picks a name of this kind under the same top name
}

// Also sends a copy of an entry to another name's thread: the name a ref
// field picked, or the one the target's state holds (assigned_to).
type Also struct {
	Field string `json:"field,omitempty"`
	State string `json:"state,omitempty"`
}

// Form is processed at a name and writes an entry into one of its
// children: a new child (target "new"), one already there ("child"), or
// the name itself ("self").
type Form struct {
	Name       string            `json:"name"`
	Title      string            `json:"title"`
	Target     string            `json:"target"`
	Label      string            `json:"label,omitempty"`         // the kind of child: ward, bed, patient
	TitleFrom  string            `json:"title_from,omitempty"`    // new: the field that names the child
	OnlyIf     map[string]string `json:"only_if,omitempty"`       // child: only in this state (a|b for either)
	OneAtATime map[string]string `json:"one_at_a_time,omitempty"` // new: not while another child is in this state
	Fields     []Field           `json:"fields"`
	Sets       map[string]string `json:"sets,omitempty"`  // the state after; "$field" is that field's value
	Also       []Also            `json:"also,omitempty"`  // copies to other names' threads
	Roles      bool              `json:"roles,omitempty"` // a role form: needs give roles, not process
}

// Node is a name in the tree.
type Node struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	App     string    `json:"app,omitempty"` // top names: the app they're of
	Kind    string    `json:"kind,omitempty"`
	Title   string    `json:"title"`
	Created time.Time `json:"created"`
	By      string    `json:"by,omitempty"`
	From    string    `json:"from,omitempty"`
}

// Entry is one processed form, in its target's thread.
type Entry struct {
	ID        string             `json:"id"`
	Node      string             `json:"node"` // whose thread it's in
	At        time.Time          `json:"at"`
	By        string             `json:"by"`
	From      string             `json:"from"` // where the form was processed
	Form      string             `json:"form"`
	FormTitle string             `json:"form_title"`
	Fields    map[string]string  `json:"fields"`
	Sets      map[string]string  `json:"sets,omitempty"`
	Kind      string             `json:"kind,omitempty"`   // the kind of name it made, if it made one
	Title     string             `json:"title,omitempty"`  // and that name's title
	App       string             `json:"app,omitempty"`    // the app of a top name it made
	Totals    map[string]float64 `json:"totals,omitempty"` // its numbers added up the tree, by field title
	Link      string             `json:"link,omitempty"`   // a copy: the name the entry is about
}

// none, as a state's value, takes the key away (a role taken back).
const none = "none"

// Tree is the folder the names live in, and the apps whose forms they use.
// state holds each name's state and kinds each name's kind, worked out
// when the tree is read and kept up to date as entries are added.
type Tree struct {
	Root  string
	Apps  map[string]*App
	mu    sync.Mutex
	state map[string]map[string]string
	kinds map[string]string // name -> kind
	apps  map[string]string // top name -> app
	nodes map[string]Node   // name -> what it is, from the entry that made it
	ids   map[string]bool   // every entry ID in the tree (Take skips those)
	codes map[string]string // top name + " " + barcode -> the name it's on
	coded map[string]string // name -> its barcode now

	outbox bool // kept in yggstore: each entry goes to the outbox too (keep.go)
}

// threadFile is the name of every name's thread.
const threadFile = "_thread.jsonl"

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

// Child is the name of label under parent.
func Child(parent, label string) string {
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

// Top is a name's top-level name: x for x.y.z.
func Top(name string) string {
	top, _, _ := strings.Cut(name, ".")
	return top
}

// Allowed says whether a state value v matches want ("a|b" for either).
func Allowed(want, v string) bool {
	return slices.Contains(strings.Split(want, "|"), v)
}

// Exists says whether the name is in the tree.
func (t *Tree) Exists(name string) bool {
	if !ValidName(name) {
		return false
	}
	fi, err := os.Stat(t.dir(name))
	return err == nil && fi.IsDir()
}

// Node is what a name is, from the entry that made it.
func (t *Tree) Node(name string) (Node, error) {
	if name == "" {
		return Node{Title: "Everything"}, nil
	}
	t.mu.Lock()
	n, ok := t.nodes[name]
	t.mu.Unlock()
	if ok {
		return n, nil
	}
	if !t.Exists(name) {
		return Node{}, fmt.Errorf("no %s", name)
	}
	for _, e := range t.Entries(name) {
		if e.Kind != "" {
			return nodeOf(e), nil
		}
	}
	return Node{Name: name, Label: name[strings.LastIndex(name, ".")+1:]}, nil
}

// nodeOf is the name an entry made.
func nodeOf(e Entry) Node {
	return Node{Name: e.Node, Label: e.Node[strings.LastIndex(e.Node, ".")+1:], App: e.App, Kind: e.Kind,
		Title: e.Title, Created: e.At, By: e.By, From: e.From}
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

// AppOf is the app a name is of, nil for the top.
func (t *Tree) AppOf(name string) *App {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.appOfLocked(name)
}

func (t *Tree) appOfLocked(name string) *App {
	if name == "" {
		return nil
	}
	return t.Apps[t.apps[Top(name)]]
}

// KindOf is a name's kind.
func (t *Tree) KindOf(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.kinds[name]
}

// Forms are the forms processed at a name: every app's top forms at the
// top, otherwise its kind's forms in its app, and the role forms.
func (t *Tree) Forms(name string) []Form {
	if name == "" {
		var out []Form
		names := make([]string, 0, len(t.Apps))
		for n := range t.Apps {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, t.Apps[n].Top...)
		}
		return out
	}
	a := t.AppOf(name)
	if a == nil {
		return nil
	}
	out := slices.Clone(a.Kinds[t.KindOf(name)])
	var roles []string
	for _, r := range a.Roles {
		roles = append(roles, r.Name)
	}
	return append(out,
		Form{Name: "give-role", Title: "Give a role", Target: "self", Roles: true,
			Fields: []Field{{Name: "person", Title: "Person", Type: "text", Required: true},
				{Name: "role", Title: "Role, here and below", Type: "choice", Choices: roles, Required: true}},
			Sets: map[string]string{"role:$person": "$role"}},
		Form{Name: "take-role", Title: "Take a role back", Target: "self", Roles: true,
			Fields: []Field{{Name: "person", Title: "Person", Type: "text", Required: true}},
			Sets:   map[string]string{"role:$person": none}})
}

// Can says whether a person may do an action (read, process or roles) at
// a name: only through a role given to them there or above it.
func (t *Tree) Can(person, action, name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.canLocked(person, action, name)
}

func (t *Tree) canLocked(person, action, name string) bool {
	if person == "" || name == "" {
		return false
	}
	a := t.appOfLocked(name)
	if a == nil {
		return false
	}
	kind := t.kinds[name]
	for at := name; at != ""; at = Parent(at) {
		r := a.Role(t.state[at]["role:"+person])
		if r == nil {
			continue
		}
		switch action {
		case "read":
			if r.Read {
				return true
			}
		case "process":
			if r.Everywhere || slices.Contains(r.At, kind) {
				return true
			}
		case "roles":
			if r.GiveRoles {
				return true
			}
		}
	}
	return false
}

// Places are the highest names a person can read: where their roles were
// given, without the ones inside another.
func (t *Tree) Places(person string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for name, st := range t.state {
		if r := st["role:"+person]; r != "" {
			if a := t.appOfLocked(name); a != nil && a.Role(r) != nil && a.Role(r).Read {
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	var top []string
	for _, n := range out {
		if len(top) == 0 || !(n == top[len(top)-1] || strings.HasPrefix(n, top[len(top)-1]+".")) {
			top = append(top, n)
		}
	}
	return top
}

// Entries is a name's thread, oldest first. Lines are added as entries
// arrive, and one from another box can be older than the last, so they're
// put in order by ID (which starts with the time). A line cut short (the
// machine stopped while writing it) is left out.
func (t *Tree) Entries(name string) []Entry {
	b, _ := os.ReadFile(filepath.Join(t.dir(name), threadFile))
	var out []Entry
	sorted := true
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		var en Entry
		if json.Unmarshal(line, &en) != nil {
			continue
		}
		if len(out) > 0 && en.ID < out[len(out)-1].ID {
			sorted = false
		}
		out = append(out, en)
	}
	if !sorted {
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	}
	return out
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
		t.kinds = map[string]string{}
		t.apps = map[string]string{}
		t.nodes = map[string]Node{}
		t.ids = map[string]bool{}
		t.codes = map[string]string{}
		t.coded = map[string]string{}
	}
	if e.ID != "" {
		t.ids[e.ID] = true
	}
	if e.Kind != "" {
		t.kinds[e.Node] = e.Kind
		t.nodes[e.Node] = nodeOf(e)
	}
	if e.App != "" {
		t.apps[e.Node] = e.App
	}
	if e.Link == "" {
		t.label(e)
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
		if v == none {
			delete(s, k)
		} else {
			s[k] = v
		}
	}
}

// barcodeFields are the barcode fields of an app's form, by the form's name.
func (a *App) barcodeFields(form string) []string {
	var out []string
	look := func(fs []Form) {
		for _, f := range fs {
			if f.Name != form {
				continue
			}
			for _, fd := range f.Fields {
				if fd.Type == "barcode" {
					out = append(out, fd.Name)
				}
			}
		}
	}
	look(a.Top)
	for _, fs := range a.Kinds {
		look(fs)
	}
	return out
}

// label notes the barcode an entry puts on its name, if its form has one:
// a new one replaces the name's old one (a label printed again).
func (t *Tree) label(e Entry) {
	appName := e.App
	if appName == "" {
		appName = t.apps[Top(e.Node)]
	}
	a := t.Apps[appName]
	if a == nil {
		return
	}
	for _, f := range a.barcodeFields(e.Form) {
		code := e.Fields[f]
		if code == "" {
			continue
		}
		top := Top(e.Node)
		if old, ok := t.coded[e.Node]; ok && t.codes[top+" "+old] == e.Node {
			delete(t.codes, top+" "+old)
		}
		t.codes[top+" "+code] = e.Node
		t.coded[e.Node] = code
	}
}

// Find gives the name a barcode is on, under the top name top.
func (t *Tree) Find(top, code string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, ok := t.codes[Top(top)+" "+strings.TrimSpace(code)]
	return n, ok
}

// Barcode gives a name's barcode now, if it has one.
func (t *Tree) Barcode(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.coded[name]
}

// Labelled are the names at or under a name that have a barcode, and
// their barcodes, in name order.
func (t *Tree) Labelled(under string) [][2]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out [][2]string
	for n, c := range t.coded {
		if under == "" || n == under || strings.HasPrefix(n, under+".") {
			out = append(out, [2]string{n, c})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

// ScanForms are the forms that can be processed at a name found by its
// barcode: the "-> here" forms of every kind of the app that has a
// barcode field (the kinds whose names wear a label).
func (a *App) ScanForms() []Form {
	coded := map[string]bool{}
	look := func(kind string, fs []Form) {
		for _, f := range fs {
			for _, fd := range f.Fields {
				if fd.Type != "barcode" {
					continue
				}
				switch f.Target {
				case "new", "child":
					coded[f.Label] = true
				case "self":
					coded[kind] = true
				}
			}
		}
	}
	look("", a.Top)
	for k, fs := range a.Kinds {
		look(k, fs)
	}
	var out []Form
	seen := map[string]bool{}
	kinds := make([]string, 0, len(coded))
	for k := range coded {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		for _, f := range a.Kinds[k] {
			if f.Target == "self" && !f.Roles && !seen[f.Name] {
				seen[f.Name] = true
				out = append(out, f)
			}
		}
	}
	return out
}

var barcodeRE = regexp.MustCompile(`^[!-~]{1,64}$`)

// Walk reads every entry in the tree, a name's oldest first, works out
// each name's state from them, and gives each to fn (for the index).
func (t *Tree) Walk(fn func(Entry) error) error {
	t.mu.Lock()
	t.state, t.kinds, t.apps, t.nodes, t.ids = nil, nil, nil, nil, nil
	t.apply(Entry{})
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
			if err := walk(Child(name, c)); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("")
}

// OfKind are the names of a kind under the same top name as near.
func (t *Tree) OfKind(kind, near string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	top := Top(near)
	var out []string
	for n, k := range t.kinds {
		if k == kind && Top(n) == top {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Submit has person `by` process form at name `at` for its child `target`
// (a label, new or already there; ignored for a form on `at` itself). The
// entry goes into the target's thread, and its copies (the form's also)
// into theirs; the first entry given is the target's.
// LabelFrom makes a name's last part from a barcode, for a new thing whose
// form has one: small letters and digits kept, anything else a -
// ("EH100177" -> "eh100177", "AB/12 3" -> "ab-12-3").
func LabelFrom(code string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(code) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 63 {
		out = strings.TrimRight(out[:63], "-")
	}
	return out
}

// Blocked says why form f can't be processed at name now, from the state
// of things alone ("" if it can): an only if that isn't met, a one at a
// time already taken, or no child in the state the form needs. Submit
// refuses for the same reasons; the page greys out such a form's button.
func (t *Tree) Blocked(name string, f Form) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.blocked(name, f)
}

func (t *Tree) blocked(name string, f Form) string {
	either := func(v string) string { return strings.ReplaceAll(v, "|", " or ") }
	switch f.Target {
	case "self":
		for _, k := range slices.Sorted(maps.Keys(f.OnlyIf)) {
			v := f.OnlyIf[k]
			if now := t.state[name][k]; !Allowed(v, now) {
				if now == "" {
					now = "not set"
				}
				title := name
				if n, ok := t.nodes[name]; ok && n.Title != "" {
					title = n.Title
				}
				return fmt.Sprintf("%s is %s, not %s", title, now, either(v))
			}
		}
	case "new":
		for _, c := range t.Children(name) {
			for k, v := range f.OneAtATime {
				if v != "" && Allowed(v, t.state[Child(name, c)][k]) {
					return fmt.Sprintf("%s is %s here already: one at a time", Child(name, c), t.state[Child(name, c)][k])
				}
			}
		}
	case "child":
		seen := false
		for _, c := range t.Children(name) {
			kid := Child(name, c)
			if t.kinds[kid] != f.Label {
				continue
			}
			ok := true
			for k, v := range f.OnlyIf {
				ok = ok && Allowed(v, t.state[kid][k])
			}
			if ok {
				return ""
			}
			seen = true
		}
		if !seen {
			return fmt.Sprintf("no %s here yet", f.Label)
		}
		var want []string
		for _, k := range slices.Sorted(maps.Keys(f.OnlyIf)) {
			want = append(want, either(f.OnlyIf[k]))
		}
		return fmt.Sprintf("no %s here is %s", f.Label, strings.Join(want, ", "))
	}
	return ""
}

func (t *Tree) Submit(at, formName, target string, fields map[string]string, by string, now time.Time) ([]Entry, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return nil, errors.New("say who you are")
	}
	if at != "" && !t.Exists(at) {
		return nil, fmt.Errorf("no %s", at)
	}
	var f *Form
	for _, x := range t.Forms(at) {
		if x.Name == formName {
			f = &x
			break
		}
	}
	if f == nil {
		return nil, fmt.Errorf("no form %q at %s", formName, orTop(at))
	}
	// Who may: anyone starts an app at the top; otherwise a role here or above.
	switch {
	case at == "":
	case f.Roles && !t.Can(by, "roles", at):
		return nil, fmt.Errorf("%s can't give roles at %s", by, at)
	case !f.Roles && !t.Can(by, "process", at):
		return nil, fmt.Errorf("%s can't process forms at %s", by, at)
	}
	clean := map[string]string{}
	for _, fd := range f.Fields {
		v := strings.TrimSpace(fields[fd.Name])
		if v == "" {
			if fd.Required {
				return nil, fmt.Errorf("%s is needed", fd.Title)
			}
			continue
		}
		switch fd.Type {
		case "number":
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return nil, fmt.Errorf("%s: a number, please", fd.Title)
			}
		case "choice":
			if !slices.Contains(fd.Choices, v) {
				return nil, fmt.Errorf("%s: pick one of %s", fd.Title, strings.Join(fd.Choices, ", "))
			}
		case "time":
			if _, err := time.ParseInLocation("2006-01-02T15:04", v, time.Local); err != nil {
				return nil, fmt.Errorf("%s: a date and time, please", fd.Title)
			}
		case "barcode":
			if !barcodeRE.MatchString(v) {
				return nil, fmt.Errorf("%s: up to 64 letters, digits or signs, no spaces", fd.Title)
			}
		case "ref":
			if t.KindOf(v) != fd.Kind || Top(v) != Top(Child(at, "x")) {
				return nil, fmt.Errorf("%s: pick a %s", fd.Title, fd.Kind)
			}
		}
		clean[fd.Name] = v
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	name := at
	if f.Target == "new" && strings.TrimSpace(target) == "" {
		for _, fd := range f.Fields { // no name given: the barcode makes it
			if fd.Type == "barcode" && clean[fd.Name] != "" {
				target = LabelFrom(clean[fd.Name])
				break
			}
		}
	}
	if f.Target != "self" {
		label := strings.ToLower(strings.TrimSpace(target))
		if !labelRE.MatchString(label) {
			return nil, fmt.Errorf("%q can't be a name: letters, digits and - only", target)
		}
		name = Child(at, label)
	}
	for _, fd := range f.Fields {
		if v := clean[fd.Name]; fd.Type == "barcode" && v != "" {
			if other, ok := t.codes[Top(name)+" "+v]; ok && other != name {
				return nil, fmt.Errorf("%s %s is on %s (%s) already", fd.Title, v, t.nodes[other].Title, other)
			}
		}
	}
	var app string // a new top name's app
	switch f.Target {
	case "new":
		if t.Exists(name) {
			return nil, fmt.Errorf("%s is there already", name)
		}
		if why := t.blocked(at, *f); why != "" {
			return nil, errors.New(why)
		}
		if at == "" {
			for _, a := range t.Apps {
				for _, tf := range a.Top {
					if tf.Name == f.Name {
						app = a.Name
					}
				}
			}
		}
	case "child":
		if !t.Exists(name) || t.kinds[name] != f.Label {
			return nil, fmt.Errorf("no %s %s", f.Label, name)
		}
		for k, v := range f.OnlyIf {
			if !Allowed(v, t.state[name][k]) {
				return nil, fmt.Errorf("%s isn't %s", name, strings.ReplaceAll(v, "|", " or "))
			}
		}
	case "self":
		if at == "" {
			return nil, errors.New("not at the top")
		}
		if why := t.blocked(at, *f); why != "" {
			return nil, errors.New(why)
		}
	default:
		return nil, fmt.Errorf("form %q: target %q", f.Name, f.Target)
	}

	sets := map[string]string{}
	for k, v := range f.Sets {
		if fld, ok := strings.CutPrefix(v, "$"); ok {
			v = clean[fld]
		}
		if pre, fld, ok := strings.Cut(k, "$"); ok {
			k = pre + clean[fld]
		}
		if v != "" {
			sets[k] = v
		}
	}
	if app != "" {
		sets["role:"+by] = t.Apps[app].Roles[0].Name // who starts it runs it
	}
	if len(sets) == 0 {
		sets = nil
	}
	var totals map[string]float64
	for _, fd := range f.Fields {
		if v, err := strconv.ParseFloat(clean[fd.Name], 64); fd.Total && err == nil {
			if totals == nil {
				totals = map[string]float64{}
			}
			totals[fd.Title] += v
		}
	}
	kind := ""
	if f.Target == "new" {
		kind = f.Label
	}
	newTitle := ""
	if kind != "" {
		if newTitle = clean[f.TitleFrom]; newTitle == "" {
			newTitle = target
		}
	}
	e := Entry{ID: newID(now), Node: name, At: now.UTC(), By: by, From: at, Form: f.Name,
		FormTitle: f.Title, Fields: clean, Sets: sets, Kind: kind, Title: newTitle, App: app, Totals: totals}
	// Where the copies go, worked out before the state changes.
	var to []string
	for _, a := range f.Also {
		dest := clean[a.Field]
		if a.State != "" {
			dest = t.state[name][a.State]
		}
		if dest != "" && dest != name && t.Exists(dest) {
			to = append(to, dest)
		}
	}
	if err := t.write(e); err != nil {
		return nil, err
	}
	t.apply(e)
	out := []Entry{e}
	for _, dest := range to {
		c := e
		c.ID, c.Node, c.Link, c.Sets, c.Kind, c.Title, c.App, c.Totals = newID(now), dest, name, nil, "", "", "", nil
		if err := t.write(c); err != nil {
			return out, err
		}
		out = append(out, c)
	}
	return out, nil
}

// lastID is the time in the newest ID made: IDs always go up, so two
// entries made in the same nanosecond (a role given, then taken back)
// keep their order when the tree is read again.
var (
	idMu   sync.Mutex
	lastID int64
)

var idRE = regexp.MustCompile(`^[0-9]{20}-[0-9a-f]{8}$`)

// Take keeps entries made elsewhere (another box, back after time
// offline): each one not here already is written into its thread, a name
// one makes is made, and the state of every name that got one is worked
// out again from its whole thread, so it comes out as if the entries had
// always been here. Nothing is checked against the forms again: they were
// checked where they were made. It gives the entries that were new here.
func (t *Tree) Take(es []Entry) ([]Entry, error) {
	// Names made first, parents before children, then the rest in time
	// order: an entry's ID can be older than the one that made its name
	// (a program recording a late event), but a name is always made
	// before anything goes in it.
	sort.SliceStable(es, func(i, j int) bool {
		mi, mj := es[i].Kind != "", es[j].Kind != ""
		if mi != mj {
			return mi
		}
		if mi {
			if di, dj := strings.Count(es[i].Node, "."), strings.Count(es[j].Node, "."); di != dj {
				return di < dj
			}
		}
		return es[i].ID < es[j].ID
	})
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ids == nil { // a tree nothing has been read into yet
		t.ids = map[string]bool{}
	}
	var fresh []Entry
	touched := map[string]bool{}
	for _, e := range es {
		if !idRE.MatchString(e.ID) || e.Node == "" || !ValidName(e.Node) {
			continue
		}
		if t.ids[e.ID] {
			continue
		}
		if e.Kind != "" && !t.Exists(e.Node) {
			if p := Parent(e.Node); p != "" && !t.Exists(p) {
				return fresh, fmt.Errorf("%s: no %s to put it in", e.Node, p)
			}
		} else if !t.Exists(e.Node) {
			return fresh, fmt.Errorf("no %s for entry %s", e.Node, e.ID)
		}
		if err := t.write(e); err != nil {
			return fresh, err
		}
		t.ids[e.ID] = true
		fresh = append(fresh, e)
		touched[e.Node] = true
	}
	for n := range touched {
		delete(t.state, n)
		delete(t.nodes, n)
		for _, e := range t.Entries(n) {
			t.apply(e)
		}
	}
	return fresh, nil
}

// Append adds an entry a program made itself, having checked who may
// (a program with its own page, such as yggsigns): no form is checked. An
// entry with Kind makes its name, whose parent must be there already
// (or be the top). Without an ID it gets a new one; with one (made by
// SameID, so every copy that records the same event gives it the same
// ID) it's added only if the tree hasn't got it, and Append says so.
func (t *Tree) Append(e Entry) (bool, error) {
	if e.Node == "" || !ValidName(e.Node) {
		return false, fmt.Errorf("%q can't be a name", e.Node)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.ID == "" {
		e.ID = newID(e.At)
	} else if !idRE.MatchString(e.ID) {
		return false, fmt.Errorf("%q isn't an entry ID", e.ID)
	} else if t.ids[e.ID] {
		return false, nil
	}
	if e.Kind != "" {
		if p := Parent(e.Node); p != "" && !t.Exists(p) {
			return false, fmt.Errorf("%s: no %s to put it in", e.Node, p)
		}
	} else if !t.Exists(e.Node) {
		return false, fmt.Errorf("no %s", e.Node)
	}
	if err := t.write(e); err != nil {
		return false, err
	}
	t.apply(e)
	return true, nil
}

// SameID is an entry ID for an event, the same wherever it's worked out:
// at its time, and a hash of what tells it apart (the sign, the person,
// the message's time). Two copies that each record the event make one
// entry between them.
func SameID(at time.Time, what ...string) string {
	h := sha256.Sum256([]byte(strings.Join(what, "\x00")))
	return fmt.Sprintf("%020d-%s", at.UnixNano(), hex.EncodeToString(h[:4]))
}

func newID(now time.Time) string {
	idMu.Lock()
	n := now.UnixNano()
	if n <= lastID {
		n = lastID + 1
	}
	lastID = n
	idMu.Unlock()
	r := make([]byte, 4)
	rand.Read(r)
	return fmt.Sprintf("%020d-%s", n, hex.EncodeToString(r))
}

// write adds an entry to the end of its name's thread (making the name's
// folder if it's new) as one line, in one write. Nothing before it is
// ever touched. When the tree is kept in yggstore, the entry goes to the
// outbox first, so none in a thread is ever left out of yggstore.
func (t *Tree) write(e Entry) error {
	if t.outbox {
		if err := t.toOutbox(e); err != nil {
			return err
		}
	}
	d := t.dir(e.Node)
	if err := os.MkdirAll(d, 0o750); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return appendLine(filepath.Join(d, threadFile), b)
}

func orTop(name string) string {
	if name == "" {
		return "the top"
	}
	return name
}
