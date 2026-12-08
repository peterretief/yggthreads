package main

// Makes examples/timebilling: YGGTHREADS_GEN=timebilling go test -run TestGenTimeBilling
// A made-up consultant and made-up clients: no real names, rates or bank details.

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

func TestGenTimeBilling(t *testing.T) {
	if os.Getenv("YGGTHREADS_GEN") != "timebilling" {
		t.Skip()
	}
	r := rand.New(rand.NewPCG(3, 5))
	tr := testTree(t, t.TempDir())
	dir := filepath.Dir(tr.Root)
	loc := time.Local
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := time.Date(today.Year(), today.Month()-4, 1, 0, 0, 0, 0, loc)
	do := func(when time.Time, by, where, form, target string, f map[string]string) {
		t.Helper()
		if _, err := tr.Submit(where, form, target, f, by, when); err != nil {
			t.Fatalf("%s %s %s: %v", where, form, target, err)
		}
	}
	ft := func(d time.Time) string { return d.Format(formTime) }
	const top, me = "jd", "Jo Daniels"
	do(start.Add(8*time.Hour), me, "", "start-practice", top, map[string]string{
		"name": "Jo Daniels Consulting", "address": "12 Example Lane\nObservatory\n7925", "phone": "021 555 0100",
		"email": "jo@example.com", "tax": "0000000000", "terms": "7",
		"bank": "J Daniels\nExample Bank\nCurrent account\nBranch 000000\nAccount number 0000000000"})
	do(start.Add(8*time.Hour+time.Minute), me, top, "give-role", "", map[string]string{"person": "Bookkeeper Adams", "role": "bookkeeper"})

	type contract struct {
		client, code, org, contact, what, label string
		rate, budget, prepaid                   int
		pro                                     bool
		name                                    string
	}
	cs := []*contract{
		{client: "hwt", code: "HWT", org: "Harbour Women's Trust", contact: "Ms N Petersen", what: "Coordination", label: "Co-Impact", rate: 825, budget: 45},
		{client: "fef", code: "FEF", org: "Fynbos Education Fund", contact: "Mr T Khan", what: "Programme support", label: "Programme", rate: 760, budget: 32},
		{client: "mrt", code: "MRT", org: "Mountain Road Trust", contact: "Ms L Davids", what: "Board support", label: "Board", rate: 1000, budget: 4},
		{client: "rfg", code: "RFG", org: "Riverside Food Garden", contact: "Mr S Arendse", what: "Fundraising", label: "Funding", rate: 880, budget: 12, prepaid: 60},
		{client: "nhs", code: "NHS", org: "Northside High School", contact: "Mrs P Naidoo", what: "Workshops", label: "Workshops", rate: 950, budget: 4, prepaid: 24},
		{client: "cao", code: "CAO", org: "Community Advice Office", contact: "Mr B Mokoena", what: "Mentoring (pro bono)", label: "", rate: 0, budget: 12, pro: true},
	}
	for i, c := range cs {
		do(start.Add(9*time.Hour+time.Duration(i)*time.Minute), me, top, "add-client", c.client, map[string]string{
			"name": c.org, "code": c.code, "contact": c.contact, "address": fmt.Sprintf("%d Main Road\nCape Town", 10+i*7),
			"phone": fmt.Sprintf("021 555 %04d", 2000+i*11), "email": "accounts@example.org"})
		c.name = top + "." + c.client + ".k1"
		f := map[string]string{"what": c.what, "label": c.label, "rate": fmt.Sprint(c.rate), "budget": fmt.Sprint(c.budget), "pro_bono": "No"}
		if c.pro {
			f["pro_bono"] = "Yes"
		}
		if c.prepaid > 0 {
			f["prepaid"] = fmt.Sprint(c.prepaid)
		}
		do(start.Add(9*time.Hour+time.Duration(i)*time.Minute+30*time.Second), me, top+"."+c.client, "add-contract", "k1", f)
	}

	type piece struct {
		name, activity, label string
		day                   time.Time
		hours                 float64
		c                     *contract
		billed                bool
	}
	var pieces []*piece
	what := map[string][]string{
		"Coordination":          {"Weekly stand-up with the programme lead", "Monthly team meeting", "Leadership collective meeting", "Phone call with the director", "Planning session for the next quarter"},
		"Administration":        {"Minutes and agenda for the collective meeting", "Calendar invitations and following up replies", "Rescheduling the anchor group meetings", "Emails and voice notes to circulate the webinar recording"},
		"Facilitation":          {"Facilitating the strategy workshop", "Running the staff workshop", "Feedback session with the learners"},
		"Fundraising":           {"Drafting the funding proposal", "Budget for the proposal", "Meeting a possible funder"},
		"Writing and reporting": {"Quarterly report to the funder", "Road map report", "Board pack"},
	}
	acts := map[string][]string{
		"hwt": {"Coordination", "Coordination", "Administration", "Fundraising"},
		"fef": {"Coordination", "Administration", "Writing and reporting"},
		"mrt": {"Writing and reporting", "Coordination"},
		"rfg": {"Fundraising", "Fundraising", "Writing and reporting"},
		"nhs": {"Facilitation", "Administration"},
		"cao": {"Coordination", "Administration"},
	}
	weights := []int{}
	for i, c := range cs {
		for range c.budget/4 + 1 {
			weights = append(weights, i)
		}
	}
	n := 0
	for d := start; d.Before(today.AddDate(0, 0, 1)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		for range 1 + r.IntN(4) {
			at := d.Add(time.Duration(16+r.IntN(3))*time.Hour + time.Duration(r.IntN(59))*time.Minute)
			if at.After(now) { // today: logged as the day goes, before now
				at = now.Add(-time.Duration(1+r.IntN(90)) * time.Minute)
			}
			c := cs[weights[r.IntN(len(weights))]]
			a := acts[c.client][r.IntN(len(acts[c.client]))]
			h := float64(1+r.IntN(10)) * 0.25
			if a == "Facilitation" {
				h = float64(2 + r.IntN(3))
			}
			n++
			p := &piece{name: fmt.Sprintf("t%04d", n), activity: a, label: c.label, day: d, hours: h, c: c}
			f := map[string]string{"date": ft(d.Add(9 * time.Hour)), "activity": a, "details": what[a][r.IntN(len(what[a]))]}
			if r.IntN(9) == 0 {
				f["free"] = fmt.Sprint(h)
			} else {
				f["hours"] = fmt.Sprint(h)
				pieces = append(pieces, p)
			}
			do(at, me, c.name, "log", p.name, f)
		}
	}

	// Invoices on the 21st for the 21st to the 20th, as Kath's are.
	seq := map[string]int{}
	for m := start.AddDate(0, 1, 0); ; m = m.AddDate(0, 1, 0) {
		issued := time.Date(m.Year(), m.Month(), 21, 10, 0, 0, 0, loc)
		if issued.After(now) {
			break
		}
		from := issued.AddDate(0, -1, 0)
		latest := issued.AddDate(0, 1, 0).After(now)
		for ci, c := range cs {
			if c.pro {
				continue
			}
			var got []*piece
			for _, p := range pieces {
				if p.c == c && !p.billed && p.day.Before(issued) {
					p.billed = true
					got = append(got, p)
				}
			}
			if len(got) == 0 {
				continue
			}
			type key struct {
				d    string
				rate int
			}
			sum := map[key]float64{}
			var keys []key
			for _, p := range got {
				k := key{strings.TrimSpace(p.activity + " " + p.label), c.rate}
				if _, ok := sum[k]; !ok {
					keys = append(keys, k)
				}
				sum[k] += p.hours
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i].d < keys[j].d })
			var lines []string
			hours, amount := 0.0, 0.0
			for _, k := range keys {
				a := sum[k] * float64(k.rate)
				lines = append(lines, fmt.Sprintf("%s | %g | %d | %.2f", k.d, sum[k], k.rate, a))
				hours += sum[k]
				amount += a
			}
			seq[c.code]++
			num := fmt.Sprintf("%s%02d/%s", c.code, seq[c.code], issued.Format("06"))
			inv := fmt.Sprintf("inv-%02d", seq[c.code])
			w := issued.Add(time.Duration(ci) * 3 * time.Minute)
			do(w, me, top+"."+c.client, "invoice", inv, map[string]string{"number": num, "issued": ft(issued.Add(-10 * time.Hour)),
				"due": ft(issued.AddDate(0, 0, 7).Add(-10 * time.Hour)), "from": ft(from.Add(-10 * time.Hour)), "to": ft(issued.AddDate(0, 0, -1).Add(-10 * time.Hour)),
				"lines": strings.Join(lines, "\n"), "hours": fmt.Sprint(hours), "amount": fmt.Sprintf("%.2f", amount)})
			for i, p := range got {
				do(w.Add(time.Duration(i+1)*time.Second), me, c.name+"."+p.name, "bill", "", map[string]string{"invoice": top + "." + c.client + "." + inv})
			}
			if latest && ci%3 == 0 {
				continue // not sent yet
			}
			sentAt := w.Add(2 * time.Hour)
			do(sentAt, me, top+"."+c.client+"."+inv, "sent", "", map[string]string{"how": "Email", "to": c.contact})
			paidAt := issued.AddDate(0, 0, 4+r.IntN(14))
			if paidAt.Before(now) && !(latest && ci%2 == 1) {
				do(paidAt, "Bookkeeper Adams", top+"."+c.client+"."+inv, "paid", "", map[string]string{"received": fmt.Sprintf("%.2f", amount), "on": ft(paidAt.Add(-time.Duration(paidAt.Hour()) * time.Hour))})
			}
		}
	}

	out := filepath.Join("examples", "timebilling")
	os.RemoveAll(out)
	os.MkdirAll(out, 0o755)
	if err := exec.Command("cp", "-r", filepath.Join(dir, "tree", top), out).Run(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d pieces of time, %d billable", n, len(pieces))
}
