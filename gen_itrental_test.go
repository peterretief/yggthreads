package main

// Makes examples/itrental: run with YGGTHREADS_GEN=itrental go test -run TestGenITRental

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestGenITRental(t *testing.T) {
	if os.Getenv("YGGTHREADS_GEN") != "itrental" {
		t.Skip()
	}
	r := rand.New(rand.NewPCG(7, 11))
	dir := t.TempDir()
	tr := testTree(t, dir)
	loc := time.Local
	today := time.Now().In(loc)
	day0 := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -95)
	at := func(d int, h, m int) time.Time { return day0.AddDate(0, 0, d).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	ft := func(d, h int) string { return at(d, h, 0).Format(formTime) }
	do := func(when time.Time, by, where, form, target string, f map[string]string) {
		t.Helper()
		if _, err := tr.Submit(where, form, target, f, by, when); err != nil {
			t.Fatalf("%s %s %s: %v", where, form, target, err)
		}
	}
	const top, owner = "it", "Owner Abrahams"
	do(at(0, 8, 0), owner, "", "start-itrental", top, map[string]string{"company": "Example IT Hire"})
	for i, p := range [][2]string{{"Manager Daniels", "manager"}, {"Sales Moodley", "sales"}, {"Sales Jacobs", "sales"}, {"Tech Ndlovu", "tech"}, {"Tech Fortuin", "tech"}, {"Bookkeeper Smith", "viewer"}} {
		do(at(0, 8, 1+i), owner, top, "give-role", "", map[string]string{"person": p[0], "role": p[1]})
	}
	sales := []string{"Sales Moodley", "Sales Jacobs"}
	techs := []string{"Tech Ndlovu", "Tech Fortuin"}

	// Stock.
	type stock struct {
		cat, name, make, spec, os string
		n, day, week, month, dep, value int
		code                            string
	}
	kinds := []stock{
		{"Laptops", "Laptop 14\"", "Lenovo ThinkPad E14", "i5, 16 GB, 512 GB SSD", "Windows 11 Pro", 18, 250, 900, 2200, 2000, 16000, "LT"},
		{"Laptops", "Laptop 15\"", "Dell Latitude 3540", "i7, 16 GB, 512 GB SSD", "Windows 11 Pro", 10, 300, 1100, 2700, 2500, 19000, "LP"},
		{"Laptops", "MacBook Air", "Apple MacBook Air M2", "M2, 8 GB, 256 GB", "macOS", 4, 400, 1500, 3500, 4000, 22000, "MB"},
		{"Desktops", "Desktop", "HP ProDesk 400 G9", "i5, 16 GB, 512 GB SSD", "Windows 11 Pro", 10, 200, 700, 1700, 1500, 12000, "DT"},
		{"Screens", "Monitor 24\"", "Philips 241V8", "24\" 1080p", "None", 12, 80, 280, 650, 500, 2400, "MN"},
		{"Touch displays", "Touch display 55\"", "Hisense 55WR6", "55\" 4K touch", "None", 3, 900, 3200, 7500, 5000, 38000, "TD"},
		{"Projectors", "Projector", "Acer X1328WH", "4500 lm, WXGA", "None", 5, 350, 1200, 2800, 2000, 9000, "PJ"},
		{"Projector screens", "Projector screen 2 m", "Tripod screen 2 m", "", "None", 3, 120, 400, 900, 500, 1800, "PS"},
		{"Printers", "Laser printer", "HP LaserJet M406", "mono A4", "None", 3, 150, 500, 1200, 1000, 7000, "PR"},
		{"Networking", "Switch 24 port", "TP-Link TL-SG1024", "24 x gigabit", "None", 4, 120, 400, 900, 800, 2500, "SW"},
		{"Networking", "Wi-Fi access point", "Ubiquiti U6 Lite", "Wi-Fi 6", "None", 4, 100, 350, 800, 800, 2600, "AP"},
	}
	var units []string
	unitCat := map[string]string{}
	status := map[string]string{}
	for i, k := range kinds {
		for j := 1; j <= k.n; j++ {
			code := fmt.Sprintf("IT-%s-%03d", k.code, j)
			f := map[string]string{"barcode": code, "name": fmt.Sprintf("%s %d", k.name, j), "category": k.cat, "make": k.make,
				"serial": fmt.Sprintf("%s%07d", k.code, r.IntN(9999999)), "spec": k.spec, "os": k.os,
				"day": fmt.Sprint(k.day), "week": fmt.Sprint(k.week), "month": fmt.Sprint(k.month), "deposit": fmt.Sprint(k.dep), "value": fmt.Sprint(k.value)}
			name := strings.ToLower(code)
			do(at(0, 9+i/4, (i%4)*10+j%10), techs[j%2], top, "add-unit", name, f)
			units = append(units, top+"."+name)
			unitCat[top+"."+name] = k.cat
			status[top+"."+name] = "ready"
		}
	}

	// Customers.
	custs := []struct{ name, kind, reg string; years int }{
		{"Bayside Conference Centre", "Business", "2009/123456/07", 15},
		{"Lindiwe Training Academy", "Business", "2015/223344/07", 9},
		{"Harbour Film Productions", "Business", "2012/554433/07", 12},
		{"Observatory Exam Centre", "Business", "2018/998877/07", 6},
		{"Cape Accounting Partners", "Business", "2004/112233/21", 20},
		{"Green Point Events", "Business", "2020/445566/07", 4},
		{"Southern Insurance Brokers", "Business", "2001/667788/07", 23},
		{"Mowbray Primary School", "Business", "NPO 123-456", 40},
		{"Sara Hendricks", "Person", "8501010000000", 0},
		{"Tom Mitchell", "Person", "9003030000000", 0},
		{"Ayanda Zulu", "Person", "9205050000000", 0},
		{"Woodstock Design Studio", "Business", "2016/778899/07", 8},
	}
	var cnames []string
	for i, c := range custs {
		f := map[string]string{"name": c.name, "type": c.kind, "id_number": c.reg, "phone": fmt.Sprintf("021 555 %04d", 1000+i*37),
			"established": map[bool]string{true: "Yes", false: "No"}[c.years >= 5]}
		if c.kind == "Business" {
			f["years"] = fmt.Sprint(c.years)
			f["contact"] = []string{"Ms Petersen", "Mr Khan", "Ms Davids", "Mr Arendse"}[i%4]
		}
		n := fmt.Sprintf("c-%03d", i+1)
		do(at(1, 9, i*3), sales[i%2], top, "add-customer", n, f)
		cnames = append(cnames, top+"."+n)
	}

	// Hires: events in time order.
	type ev struct {
		when time.Time
		fn   func()
	}
	var evs []ev
	add := func(w time.Time, fn func()) { evs = append(evs, ev{w, fn}) }
	jobs := []struct {
		what string
		need map[string]int
	}{
		{"Conference", map[string]int{"Laptops": 10, "Projectors": 2, "Projector screens": 2, "Touch displays": 1}},
		{"Training course", map[string]int{"Laptops": 12, "Networking": 2, "Projectors": 1}},
		{"Online exams", map[string]int{"Desktops": 8, "Screens": 8, "Networking": 2}},
		{"Film shoot office", map[string]int{"Laptops": 4, "Printers": 1, "Networking": 1}},
		{"Year-end audit team", map[string]int{"Laptops": 6, "Screens": 4, "Printers": 1}},
		{"Laptop while mine is in repair", map[string]int{"Laptops": 1}},
		{"Remote work, a month", map[string]int{"Laptops": 1, "Screens": 1}},
		{"Exhibition stand", map[string]int{"Touch displays": 2, "Laptops": 1}},
		{"Board meeting", map[string]int{"Projectors": 1, "Projector screens": 1, "Laptops": 1}},
	}
	hireN := 0
	for d := 8; d < 101; d += 2 + r.IntN(2) {
		start := d
		hireN++
		hn := fmt.Sprintf("h-%03d", hireN)
		cust := cnames[r.IntN(len(cnames))]
		ci := 0
		for i, c := range cnames {
			if c == cust {
				ci = i
			}
		}
		j := jobs[r.IntN(len(jobs))]
		if custs[ci].kind == "Person" {
			j = jobs[5+r.IntN(2)]
		}
		long := j.what == "Remote work, a month"
		days := 1 + r.IntN(4)
		if long {
			days = 30
		} else if r.IntN(4) == 0 {
			days = 7
		}
		end := start + days - 1
		hire := cust + "." + hn
		s := sales[r.IntN(2)]
		var lines []string
		need := map[string]int{}
		total := 0
		for cat, n := range j.need {
			need[cat] = n
			for _, k := range kinds {
				if k.cat == cat {
					rate := k.day * days
					if days >= 7 {
						rate = k.week * days / 7
					}
					if long {
						rate = k.month
					}
					total += rate * n
					break
				}
			}
			lines = append(lines, fmt.Sprintf("%d x %s", n, cat))
		}
		sort.Strings(lines)
		deposit := total / 3 / 100 * 100
		deliver := "Collect from us"
		if custs[ci].years >= 5 && total >= 3000 && r.IntN(2) == 0 {
			deliver = "Deliver"
		}
		quoteDay := max(start-5-r.IntN(5), 2)
		var given []string
		if quoteDay > 95 {
			continue
		}
		add(at(quoteDay, 10, r.IntN(50)), func() {
			f := map[string]string{"what": j.what, "start": ft(start, 9), "end": ft(end, 17), "units": strings.Join(lines, "\n"),
				"software": "Standard list only", "delivery": deliver, "rental": fmt.Sprint(total), "deposit": fmt.Sprint(deposit)}
			if deliver == "Deliver" {
				f["delivery_fee"] = "450"
			}
			if r.IntN(3) == 0 {
				f["software"] = "Standard list and Microsoft Office"
			}
			do(at(quoteDay, 10, r.IntN(50)), s, cust, "quote", hn, f)
		})
		if r.IntN(12) == 0 { // quoted, went elsewhere
			if quoteDay+3 <= 95 {
				add(at(quoteDay+3, 11, 0), func() { do(at(quoteDay+3, 11, 0), s, hire, "cancel", "", map[string]string{"why": "Went with another supplier"}) })
			}
			continue
		}
		sd := quoteDay + 1
		steps := []struct {
			d, h int
			fn   func(time.Time)
		}{
			{sd, 12, func(w time.Time) {
				do(w, s, hire, "schedule", "", map[string]string{"number": fmt.Sprintf("RS-%05d", 10200+hireN), "signed_by": []string{"Ms Petersen", "Mr Khan", "Ms Davids", custs[ci].name}[r.IntN(4)]})
			}},
			{sd + 1, 10, func(w time.Time) {
				how := "EFT"
				f := map[string]string{"rental": fmt.Sprint(total), "vat": fmt.Sprint(total * 15 / 100), "deposit": fmt.Sprint(deposit)}
				if r.IntN(3) == 0 {
					how = "Card (4% added)"
					f["surcharge"] = fmt.Sprint((total*115/100 + deposit) * 4 / 100)
				}
				f["how"] = how
				do(w, "Manager Daniels", hire, "paid", "", f)
			}},
			{start - 1, 11, func(w time.Time) {
				tech := techs[r.IntN(2)]
				for cat, n := range need {
					for _, u := range units {
						if n == 0 {
							break
						}
						if unitCat[u] == cat && status[u] == "ready" {
							do(w, tech, u, "give-out", "", map[string]string{"hire": hire})
							status[u] = "out"
							given = append(given, u)
							n--
							w = w.Add(time.Minute)
						}
					}
				}
				sw := "Windows 11 Pro, Chrome, Adobe Reader, Zoom, Teams"
				do(w, tech, hire, "ready", "", map[string]string{"by": tech, "software": sw})
			}},
			{start - 1, 15, func(w time.Time) {
				f := map[string]string{"how": "Collected", "who": "Driver for " + custs[ci].name}
				if deliver == "Deliver" {
					f["how"], f["delivery"], f["who"] = "Delivered", "450", "Reception, "+custs[ci].name
					w = at(start, 7, 30)
				}
				do(w, s, hire, "out", "", f)
			}},
		}
		if !long && r.IntN(8) == 0 {
			newEnd := end + 2
			steps = append(steps, struct {
				d, h int
				fn   func(time.Time)
			}{end, 10, func(w time.Time) {
				do(w, s, hire, "extend", "", map[string]string{"end": ft(newEnd, 17), "rental": fmt.Sprint(total / days * 2), "paid": "Yes"})
			}})
			end = newEnd
		}
		damaged := r.IntN(10) == 0
		if damaged {
			steps = append(steps, struct {
				d, h int
				fn   func(time.Time)
			}{start + days/2, 14, func(w time.Time) {
				do(w, s, hire, "incident", "", map[string]string{"what": "Damaged", "details": "Laptop dropped, screen cracked. Client reported it the same day.", "swapped": "No"})
			}})
		}
		steps = append(steps, struct {
			d, h int
			fn   func(time.Time)
		}{end + 1, 8, func(w time.Time) {
			tech := techs[r.IntN(2)]
			for i, u := range given {
				cond := "Good"
				if damaged && i == 0 {
					cond = "Damaged"
				} else if r.IntN(10) == 0 {
					cond = "Dirty"
				}
				f := map[string]string{"condition": cond}
				if unitCat[u] == "Printers" {
					f["pages"] = fmt.Sprint(200 + r.IntN(2000))
				}
				do(w, tech, u, "check-in", "", f)
				status[u] = "to check"
				w = w.Add(time.Minute)
			}
			do(w, tech, hire, "back", "", nil)
		}}, struct {
			d, h int
			fn   func(time.Time)
		}{end + 1, 13, func(w time.Time) {
			found, owed := "All good", 0
			if damaged {
				found, owed = "Damage", min(deposit/2/100*100, 2800)
			}
			do(w, "Manager Daniels", hire, "inspected", "", map[string]string{"found": found, "owed": fmt.Sprint(owed), "refunded": fmt.Sprint(deposit - owed)})
		}}, struct {
			d, h int
			fn   func(time.Time)
		}{end + 2, 10, func(w time.Time) {
			tech := techs[r.IntN(2)]
			for i, u := range given {
				if damaged && i == 0 {
					do(w, tech, u, "repair", "", map[string]string{"fault": "Cracked screen"})
					status[u] = "in repair"
					w2 := at(end+6, 15, 0)
					add(w2, func() {
						do(w2, tech, u, "repaired", "", map[string]string{"work": "New screen fitted", "cost": "2800"})
						do(w2.Add(time.Hour), tech, u, "prepare", "", map[string]string{"wipe": "Reinstalled from image", "image": "Windows 11 Pro", "test": "Passed"})
						status[u] = "ready"
					})
					continue
				}
				f := map[string]string{"wipe": "Reinstalled from image", "image": "None", "test": "Passed"}
				if unitCat[u] == "Laptops" || unitCat[u] == "Desktops" {
					f["image"] = "Windows 11 Pro"
				}
				do(w, tech, u, "prepare", "", f)
				status[u] = "ready"
				w = w.Add(2 * time.Minute)
			}
		}})
		for _, st := range steps {
			st := st
			w := at(st.d, st.h, r.IntN(40))
			add(w, func() { st.fn(w) })
		}
	}

	// Two leases.
	lease := func(ci, d int, what string, units, monthly int, term string) {
		c := cnames[ci]
		add(at(d, 9, 0), func() {
			do(at(d, 9, 0), "Manager Daniels", c, "lease", "l-001", map[string]string{"what": what, "term": term, "units": fmt.Sprint(units),
				"monthly": fmt.Sprint(monthly), "debit_day": "1", "starts": ft(d+3, 9)})
			n := 0
			w := at(d+2, 10, 0)
			for _, u := range unitsFree(units, "Laptops", unitCat, status, nil) {
				do(w, "Tech Ndlovu", u, "lease-out", "", map[string]string{"lease": c + ".l-001"})
				status[u] = "leased"
				n++
				w = w.Add(time.Minute)
			}
		})
		for m := d + 30; m <= 95; m += 30 {
			add(at(m, 6, 0), func() {
				do(at(m, 6, 0), "Manager Daniels", c+".l-001", "debit", "", map[string]string{"month": at(m, 6, 0).Format("January 2006"), "result": "Paid", "amount": fmt.Sprint(monthly)})
			})
		}
	}
	lease(6, 4, "Office laptops", 10, 6900, "36 months")
	lease(4, 20, "Audit team laptops", 12, 8400, "24 months")

	sort.SliceStable(evs, func(i, j int) bool { return evs[i].when.Before(evs[j].when) })
	for i := 0; i < len(evs); i++ { // events may add later events
		sort.SliceStable(evs[i:], func(a, b int) bool { return evs[i+a].when.Before(evs[i+b].when) })
		if evs[i].when.After(today) {
			continue
		}
		evs[i].fn()
	}
	// a support call and a note
	do(at(60, 14, 0), "Tech Fortuin", cnames[0], "support", "", map[string]string{"job": "Set up the conference Wi-Fi and the presenter laptops on site", "hours": "3", "charged": "1950"})

	out := filepath.Join("examples", "itrental")
	os.RemoveAll(out)
	if err := exec.Command("cp", "-r", filepath.Join(dir, "tree", top), filepath.Join(out, top)).Run(); err != nil {
		os.MkdirAll(out, 0o755)
		if err := exec.Command("cp", "-r", filepath.Join(dir, "tree", top), out).Run(); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d hires", hireN)
}

func unitsFree(n int, cat string, unitCat, status map[string]string, _ []string) []string {
	var out []string
	keys := make([]string, 0, len(unitCat))
	for u := range unitCat {
		keys = append(keys, u)
	}
	sort.Strings(keys)
	for _, u := range keys {
		if len(out) < n && unitCat[u] == cat && status[u] == "ready" {
			out = append(out, u)
		}
	}
	return out
}
