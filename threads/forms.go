package threads

// An app is one .forms file: its roles, the forms that start it at the
// top, and for each kind of name, the forms processed there. For example:
//
//	app hospital "Hospital"
//
//	role admin: process everywhere, read, give roles
//	role nurse: process at ward bed, read
//
//	top form open-hospital "Open hospital" -> new hospital
//	  title from hospital
//	  hospital "Hospital's name": text required
//
//	kind bed
//	  form admit "Admit patient" -> new patient
//	    one at a time: status = admitted
//	    title from patient
//	    patient "Patient's name": text required
//	    reason "Reason": long required
//	    sets status = admitted
//	  form discharge "Discharge" -> patient
//	    only if status = admitted
//	    outcome "Outcome": choice Home | Transferred
//	    sets status = discharged
//
// A form line ends with -> new KIND (it makes a child of that kind), -> KIND
// (it's for a child of that kind already there) or -> here (the name it's
// processed at). Under it, a line NAME "Title": TYPE is a field, where TYPE
// is text, long, number, time, barcode, choice A | B, or ref KIND, followed
// by any of required and total. A barcode is what's printed on the thing's
// label: no two names under one top name may have the same one, and
// scanning it finds the name (Tree.Find). The other lines are:
//
//	title from FIELD          the new name's title
//	one at a time: K = V      new: not while another child has K = V
//	only if K = V | W         the child must have K = V or W
//	sets K = V                the child's state after; V may be $FIELD
//	also to FIELD             a copy to the name a ref field picked
//	also to state K           a copy to the name the child's K holds
//
// A role says where it may process forms (everywhere, or at the kinds
// named), whether it reads, and whether it gives roles. A role is given at
// a name and holds there and everywhere under it. Whoever starts an app at
// the top gets its first role there.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Role is what a role may do, wherever it's given and below.
type Role struct {
	Name       string   `json:"name"`
	Everywhere bool     `json:"everywhere,omitempty"`
	At         []string `json:"at,omitempty"` // kinds it may process forms at
	Read       bool     `json:"read,omitempty"`
	GiveRoles  bool     `json:"give_roles,omitempty"`
}

// App is one .forms file.
type App struct {
	Name  string            `json:"name"`
	Title string            `json:"title"`
	Roles []Role            `json:"roles"`
	Top   []Form            `json:"top"`
	Kinds map[string][]Form `json:"kinds"`
	File  string            `json:"-"`
}

// Role finds a role by name.
func (a *App) Role(name string) *Role {
	for i := range a.Roles {
		if a.Roles[i].Name == name {
			return &a.Roles[i]
		}
	}
	return nil
}

var (
	appLine   = regexp.MustCompile(`^app\s+([a-z0-9-]+)\s+"([^"]*)"$`)
	roleLine  = regexp.MustCompile(`^role\s+([a-z0-9-]+)\s*:\s*(.+)$`)
	kindLine  = regexp.MustCompile(`^kind\s+([a-z0-9-]+)$`)
	formLine  = regexp.MustCompile(`^(top\s+)?form\s+([a-z0-9-]+)\s+"([^"]*)"\s*->\s*(new\s+)?([a-z0-9-]+)$`)
	fieldLine = regexp.MustCompile(`^([a-z0-9_]+)\s+"([^"]*)"\s*:\s*(.+)$`)
	kvLine    = regexp.MustCompile(`^([a-z0-9_:$]+)\s*=\s*(.+)$`)
)

// LoadApps reads every .forms file in dir.
func LoadApps(dir string) (map[string]*App, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.forms"))
	apps := map[string]*App{}
	forms := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		a, err := ParseApp(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		a.File = f
		if apps[a.Name] != nil {
			return nil, fmt.Errorf("%s: app %s is in %s already", f, a.Name, apps[a.Name].File)
		}
		for _, tf := range a.Top {
			if other, ok := forms[tf.Name]; ok {
				return nil, fmt.Errorf("%s: top form %s is in app %s already", f, tf.Name, other)
			}
			forms[tf.Name] = a.Name
		}
		apps[a.Name] = a
	}
	if len(apps) == 0 {
		return nil, fmt.Errorf("no .forms files in %s", dir)
	}
	return apps, nil
}

// ParseApp reads the text of a .forms file.
func ParseApp(text string) (*App, error) {
	a := &App{Kinds: map[string][]Form{}}
	var kind string // the kind being read; "" before any
	var form *Form
	finish := func() {}
	sc := bufio.NewScanner(strings.NewReader(text))
	n := 0
	bad := func(format string, args ...any) error {
		return fmt.Errorf("line %d: "+format, append([]any{n}, args...)...)
	}
	for sc.Scan() {
		n++
		raw := sc.Text()
		if i := strings.Index(raw, "#"); i >= 0 && !strings.Contains(raw[:i], `"`) {
			raw = raw[:i]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if indent == 0 {
			finish()
			finish = func() {}
			form = nil
		}
		switch {
		case indent == 0 && appLine.MatchString(line):
			m := appLine.FindStringSubmatch(line)
			a.Name, a.Title = m[1], m[2]
		case indent == 0 && roleLine.MatchString(line):
			m := roleLine.FindStringSubmatch(line)
			r := Role{Name: m[1]}
			for _, part := range strings.Split(m[2], ",") {
				w := strings.Fields(part)
				switch {
				case len(w) == 2 && w[0] == "process" && w[1] == "everywhere":
					r.Everywhere = true
				case len(w) >= 3 && w[0] == "process" && w[1] == "at":
					r.At = append(r.At, w[2:]...)
				case len(w) == 1 && w[0] == "read":
					r.Read = true
				case len(w) == 2 && w[0] == "give" && w[1] == "roles":
					r.GiveRoles = true
				default:
					return nil, bad("role %s: %q? (process everywhere, process at KIND..., read, give roles)", r.Name, strings.TrimSpace(part))
				}
			}
			a.Roles = append(a.Roles, r)
		case indent == 0 && kindLine.MatchString(line):
			kind = kindLine.FindStringSubmatch(line)[1]
			if _, ok := a.Kinds[kind]; !ok {
				a.Kinds[kind] = nil
			}
		case formLine.MatchString(line):
			m := formLine.FindStringSubmatch(line)
			top := m[1] != ""
			if top != (indent == 0) {
				return nil, bad("a top form starts at the line's start; a kind's forms are indented under it")
			}
			if !top && kind == "" {
				return nil, bad("form %s: under which kind?", m[2])
			}
			f := Form{Name: m[2], Title: m[3]}
			switch {
			case m[4] != "":
				f.Target, f.Label = "new", m[5]
			case m[5] == "here":
				f.Target = "self"
			default:
				f.Target, f.Label = "child", m[5]
			}
			if top && f.Target != "new" {
				return nil, bad("a top form makes something: -> new KIND")
			}
			k := kind
			if top {
				a.Top = append(a.Top, f)
				form = &a.Top[len(a.Top)-1]
			} else {
				a.Kinds[k] = append(a.Kinds[k], f)
				form = &a.Kinds[k][len(a.Kinds[k])-1]
			}
		case form != nil && indent > 0:
			if err := formOption(form, line); err != nil {
				return nil, bad("%v", err)
			}
		default:
			return nil, bad("%q?", line)
		}
	}
	if a.Name == "" {
		return nil, fmt.Errorf(`no app line (app NAME "Title")`)
	}
	if len(a.Roles) == 0 {
		return nil, fmt.Errorf("no roles: the first one is given to whoever starts the app")
	}
	if len(a.Top) == 0 {
		return nil, fmt.Errorf("no top form: nothing starts the app")
	}
	// Every kind a form makes or acts on, or a role names, must be there.
	known := func(k string) bool { _, ok := a.Kinds[k]; return ok }
	check := func(f Form, where string) error {
		if f.Label != "" && !known(f.Label) {
			return fmt.Errorf("%s form %s: no kind %s", where, f.Name, f.Label)
		}
		for _, fd := range f.Fields {
			if fd.Type == "ref" && !known(fd.Kind) {
				return fmt.Errorf("%s form %s, field %s: no kind %s", where, f.Name, fd.Name, fd.Kind)
			}
		}
		return nil
	}
	for _, f := range a.Top {
		if err := check(f, "top"); err != nil {
			return nil, err
		}
	}
	for k, fs := range a.Kinds {
		for _, f := range fs {
			if err := check(f, "kind "+k); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range a.Roles {
		for _, k := range r.At {
			if !known(k) {
				return nil, fmt.Errorf("role %s: no kind %s", r.Name, k)
			}
		}
	}
	return a, nil
}

func formOption(f *Form, line string) error {
	if m := fieldLine.FindStringSubmatch(line); m != nil {
		fd := Field{Name: m[1], Title: m[2]}
		spec := m[3]
		if t, rest, ok := strings.Cut(spec, "choice "); ok && strings.TrimSpace(t) == "" {
			// choice A | B | C [required]
			for _, c := range strings.Split(rest, "|") {
				c = strings.TrimSpace(c)
				if w, ok := strings.CutSuffix(c, " required"); ok {
					c, fd.Required = strings.TrimSpace(w), true
				}
				fd.Choices = append(fd.Choices, c)
			}
			fd.Type = "choice"
			f.Fields = append(f.Fields, fd)
			return nil
		}
		w := strings.Fields(spec)
		switch w[0] {
		case "text", "long", "number", "time", "barcode":
			fd.Type = w[0]
			w = w[1:]
		case "ref":
			if len(w) < 2 {
				return fmt.Errorf("field %s: ref which kind?", fd.Name)
			}
			fd.Type, fd.Kind = "ref", w[1]
			w = w[2:]
		default:
			return fmt.Errorf("field %s: %q isn't a type (text, long, number, time, barcode, choice A | B, ref KIND)", fd.Name, w[0])
		}
		for _, x := range w {
			switch x {
			case "required":
				fd.Required = true
			case "total":
				if fd.Type != "number" {
					return fmt.Errorf("field %s: only a number adds up", fd.Name)
				}
				fd.Total = true
			default:
				return fmt.Errorf("field %s: %q? (required, total)", fd.Name, x)
			}
		}
		if fd.Type == "" {
			fd.Type = "text"
		}
		f.Fields = append(f.Fields, fd)
		return nil
	}
	kv := func(s string) (string, string, error) {
		m := kvLine.FindStringSubmatch(strings.TrimSpace(s))
		if m == nil {
			return "", "", fmt.Errorf("%q: KEY = VALUE", s)
		}
		return m[1], strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(m[2]), " | ", "|"), " |", "|"), nil
	}
	switch {
	case strings.HasPrefix(line, "title from "):
		f.TitleFrom = strings.TrimSpace(strings.TrimPrefix(line, "title from "))
	case strings.HasPrefix(line, "one at a time:"):
		k, v, err := kv(strings.TrimPrefix(line, "one at a time:"))
		if err != nil {
			return err
		}
		f.OneAtATime = map[string]string{k: v}
	case strings.HasPrefix(line, "only if "):
		k, v, err := kv(strings.TrimPrefix(line, "only if "))
		if err != nil {
			return err
		}
		if f.OnlyIf == nil {
			f.OnlyIf = map[string]string{}
		}
		f.OnlyIf[k] = v
	case strings.HasPrefix(line, "sets "):
		k, v, err := kv(strings.TrimPrefix(line, "sets "))
		if err != nil {
			return err
		}
		if f.Sets == nil {
			f.Sets = map[string]string{}
		}
		f.Sets[k] = v
	case strings.HasPrefix(line, "also to state "):
		f.Also = append(f.Also, Also{State: strings.TrimSpace(strings.TrimPrefix(line, "also to state "))})
	case strings.HasPrefix(line, "also to "):
		f.Also = append(f.Also, Also{Field: strings.TrimSpace(strings.TrimPrefix(line, "also to "))})
	default:
		return fmt.Errorf("%q? (a field NAME \"Title\": TYPE, or title from, one at a time, only if, sets, also to)", line)
	}
	return nil
}
