package main

// The rental example's data (its forms are apps/rental.forms): an invented
// tool and PC hire company, `eh`, with two branches, their stock (each item
// with a barcode), customers, and `days` days of renting out and checking
// in, repairs, data wipes, safety checks, a stock take and write-offs, all
// processed through the forms by the people given roles to do so.

import (
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"math"
	"math/rand/v2"
	"time"
)

type stockLine struct {
	name, category, make string
	rate, deposit, cost  int
	n                    int // how many each branch has
}

var rentalStock = []stockLine{
	{"Rotary hammer drill", "Power tools", "Bosch GBH 2-26", 180, 500, 3200, 4},
	{"Cordless drill", "Power tools", "Makita DDF484", 120, 300, 2600, 6},
	{"Angle grinder 230 mm", "Power tools", "Makita GA9020", 110, 300, 1900, 4},
	{"Circular saw", "Power tools", "DeWalt DWE560", 150, 400, 2800, 3},
	{"Tile cutter", "Hand tools", "Rubi TS-66", 160, 500, 4100, 2},
	{"Pipe wrench set", "Hand tools", "Ridgid", 60, 200, 1200, 3},
	{"Lawnmower", "Garden", "Honda HRX476", 260, 800, 9800, 2},
	{"Brush cutter", "Garden", "Stihl FS 120", 220, 600, 6900, 3},
	{"Extension ladder 7 m", "Ladders and access", "Werner", 140, 500, 4800, 3},
	{"Scaffold tower", "Ladders and access", "Boss Clima", 450, 1500, 21000, 2},
	{"Plate compactor", "Concrete and compaction", "Wacker VP1550", 420, 1500, 24000, 2},
	{"Concrete mixer 160 l", "Concrete and compaction", "Belle", 280, 800, 8900, 2},
	{"Generator 5.5 kVA", "Generators and pumps", "Honda EG5500", 520, 2000, 26000, 3},
	{"Submersible pump", "Generators and pumps", "Grundfos Unilift", 190, 600, 5200, 2},
	{"Laptop 14\"", "Laptops", "Lenovo ThinkPad T14", 250, 2000, 18500, 8},
	{"Laptop 15\"", "Laptops", "Dell Latitude 5540", 270, 2000, 19900, 6},
	{"Desktop PC", "Desktops", "HP EliteDesk 800", 180, 1500, 11500, 6},
	{"Monitor 24\"", "Monitors", "Dell P2422H", 70, 500, 3300, 10},
	{"Projector", "Projectors and screens", "Epson EB-FH52", 350, 2000, 14200, 3},
	{"Projector screen 2 m", "Projectors and screens", "Mustang", 120, 400, 2400, 3},
	{"Laser printer", "Printers", "HP LaserJet M404", 140, 800, 5600, 3},
	{"Wi-Fi router kit", "Networking", "TP-Link Deco X20 (3)", 110, 600, 4200, 4},
	{"24-port switch", "Networking", "Netgear GS324", 90, 500, 2900, 2},
	{"PA speaker pair", "Audio and video", "JBL EON712", 480, 2500, 27000, 2},
}

var rentalCustomers = []struct{ name, kind, terms string }{
	{"Mokoena Builders", "Business", "On account"}, {"Green Valley School", "Business", "On account"},
	{"Thandi Nkosi", "Person", "Cash or card"}, {"Johan Botha", "Person", "Cash or card"},
	{"Riverside Events", "Business", "On account"}, {"Pillay Plumbing", "Business", "On account"},
	{"Grace Ndlovu", "Person", "Cash or card"}, {"Sunrise Accounting", "Business", "On account"},
	{"Kabelo Dlamini", "Person", "Cash or card"}, {"Harbour Church", "Business", "Cash or card"},
	{"Fourie Landscaping", "Business", "On account"}, {"Ahmed Jacobs", "Person", "Cash or card"},
	{"Example Conference Centre", "Business", "On account"}, {"Lerato Khumalo", "Person", "Cash or card"},
	{"Oak Lane Body Corporate", "Business", "On account"}, {"Naledi Smith", "Person", "Cash or card"},
}

// SeedRental makes the example company eh with `days` days of business.
func SeedRental(t *threads.Tree, days int) (int, error) {
	if days < 14 {
		days = 14
	}
	start := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Truncate(24 * time.Hour)
	s := &seeder{t: t, at: start.Add(-48 * time.Hour)}
	const (
		owner   = "Owner Venter"
		manager = "Manager Naidoo"
		bench   = "Workshop Mthembu"
	)
	counters := map[string][]string{"north": {"Counter Adams", "Counter Olivier"}, "south": {"Counter Peters", "Counter Mahlangu"}}
	do := s.do
	if err := do(owner, "", "start-rental", "eh", map[string]string{"company": "Example Tool & PC Hire"}); err != nil {
		return s.n, err
	}
	if err := do(owner, "eh", "give-role", "", map[string]string{"person": manager, "role": "manager"}); err != nil {
		return s.n, err
	}
	if err := do(owner, "eh", "give-role", "", map[string]string{"person": bench, "role": "workshop"}); err != nil {
		return s.n, err
	}
	if err := do(owner, "eh", "give-role", "", map[string]string{"person": "Bookkeeper Smith", "role": "viewer"}); err != nil {
		return s.n, err
	}
	for i, b := range []struct{ label, name, addr string }{{"north", "North depot", "12 Industrial Road"}, {"south", "South depot", "4 Harbour Street"}} {
		if err := do(manager, "eh", "open-branch", b.label, map[string]string{"branch": b.name, "address": b.addr, "phone": fmt.Sprintf("010 555 02%02d", i)}); err != nil {
			return s.n, err
		}
		// Counter staff work at their own branch, and with every customer.
		for _, c := range counters[b.label] {
			if err := do(manager, "eh", "give-role", "", map[string]string{"person": c, "role": "counter"}); err != nil {
				return s.n, err
			}
		}
	}
	var customers []string
	for i, c := range rentalCustomers {
		label := fmt.Sprintf("c-%03d", i+1)
		if err := do(counters["north"][i%2], "eh", "add-customer", label, map[string]string{"name": c.name, "type": c.kind, "terms": c.terms,
			"phone": fmt.Sprintf("08%d 555 %04d", 2+i%3, 1000+i*37)}); err != nil {
			return s.n, err
		}
		customers = append(customers, "eh."+label)
	}
	type item struct {
		name, branch string
		line         stockLine
		out          bool
		cust         string
		since, due   time.Time
		gone         bool
		broken       bool
	}
	var items []*item
	code := 100000
	for _, br := range []string{"north", "south"} {
		for _, l := range rentalStock {
			for k := 1; k <= l.n; k++ {
				code++
				label := fmt.Sprintf("i%d", code)
				it := &item{name: "eh." + br + "." + label, branch: br, line: l}
				if err := do(manager, "eh."+br, "add-item", label, map[string]string{"barcode": fmt.Sprintf("EH%d", code), "name": l.name,
					"category": l.category, "make": l.make, "serial": fmt.Sprintf("SN%X", rand.Uint32()),
					"day_rate": fmt.Sprint(l.rate), "deposit": fmt.Sprint(l.deposit), "cost": fmt.Sprint(l.cost)}); err != nil {
					return s.n, err
				}
				items = append(items, it)
			}
		}
	}
	pc := map[string]bool{"Laptops": true, "Desktops": true}
	tool := map[string]bool{"Power tools": true, "Garden": true, "Concrete and compaction": true, "Generators and pumps": true}
	stocktake := start.Add(time.Duration(days*2/3) * 24 * time.Hour)
	for d := 0; d < days; d++ {
		day := start.Add(time.Duration(d) * 24 * time.Hour)
		if day.Weekday() == time.Sunday {
			continue
		}
		s.at = day.Add(7*time.Hour + 30*time.Minute)
		counter := func(br string) string { return counters[br][rand.IntN(2)] }
		// Back first: whatever's due today or earlier comes back (a few late).
		for _, it := range items {
			if !it.out || it.due.After(day.Add(18*time.Hour)) || (rand.IntN(5) == 0 && day.Sub(it.due) < 72*time.Hour) {
				continue
			}
			nd := int(math.Ceil(day.Add(10*time.Hour).Sub(it.since).Hours() / 24))
			if nd < 1 {
				nd = 1
			}
			cond, extra := "Good", ""
			switch r := rand.IntN(20); {
			case r == 0:
				cond, extra, it.broken = "Damaged", fmt.Sprint(it.line.rate*2), true
			case r == 1:
				cond, extra = "Needs cleaning", "150"
			case r == 2:
				cond, extra = "Parts missing", fmt.Sprint(it.line.rate)
			}
			if err := s.form(counter(it.branch), it.name, "check-in", map[string]string{"condition": cond, "charged": fmt.Sprint(nd * it.line.rate), "extra": extra}); err != nil {
				return s.n, err
			}
			it.out = false
			if pc[it.line.category] {
				if err := s.form(bench, it.name, "wipe", map[string]string{"how": []string{"Factory reset", "Reinstalled from image", "Reinstalled from image", "Secure erase"}[rand.IntN(4)]}); err != nil {
					return s.n, err
				}
			}
			if it.broken {
				if err := s.form(bench, it.name, "repair", map[string]string{"fault": []string{"Doesn't start", "Cracked casing", "Cable damaged", "Screen cracked", "Overheats"}[rand.IntN(5)]}); err != nil {
					return s.n, err
				}
			}
		}
		// The workshop: repairs done after a few days, and safety checks.
		for _, it := range items {
			if it.broken && !it.gone && rand.IntN(4) == 0 {
				if rand.IntN(8) == 0 {
					if err := s.form(manager, it.name, "write-off", map[string]string{"reason": "Beyond repair", "recovered": fmt.Sprint(it.line.cost / 10)}); err != nil {
						return s.n, err
					}
					it.gone = true
					continue
				}
				if err := s.form(bench, it.name, "repaired", map[string]string{"work": []string{"Replaced switch", "New cable", "Replaced screen", "Cleaned and serviced", "New carbon brushes"}[rand.IntN(5)], "repair_cost": fmt.Sprint(100 + rand.IntN(9)*50)}); err != nil {
					return s.n, err
				}
				it.broken = false
			}
			if !it.out && !it.broken && !it.gone && tool[it.line.category] && rand.IntN(60) == 0 {
				res := "Passed"
				if rand.IntN(15) == 0 {
					res = "Failed"
				}
				if err := s.form(bench, it.name, "test", map[string]string{"result": res}); err != nil {
					return s.n, err
				}
			}
		}
		// Out: a few hires a day, sometimes several items to one customer.
		for h := rand.IntN(6) + 2; h > 0; h-- {
			cust := customers[rand.IntN(len(customers))]
			br := []string{"north", "south"}[rand.IntN(2)]
			want := 1 + rand.IntN(3)
			cat := ""
			for _, it := range shuffled(items) {
				if want == 0 {
					break
				}
				if it.branch != br || it.out || it.broken || it.gone || (cat != "" && it.line.category != cat) {
					continue
				}
				cat = it.line.category
				nd := []int{1, 1, 2, 3, 5, 7, 14}[rand.IntN(7)]
				it.out, it.cust, it.since = true, cust, s.at
				it.due = day.Add(time.Duration(nd)*24*time.Hour + 17*time.Hour)
				if err := s.form(counter(br), it.name, "rent", map[string]string{"customer": cust, "due": it.due.Format("2006-01-02T15:04"),
					"deposit_taken": fmt.Sprint(it.line.deposit), "contract": fmt.Sprintf("C%05d", 10000+s.n)}); err != nil {
					return s.n, err
				}
				want--
			}
		}
		// One stock take at the north depot, two thirds of the way in.
		if day.Equal(stocktake) {
			s.at = day.Add(17 * time.Hour)
			for _, it := range items {
				if it.branch != "north" || it.gone || rand.IntN(25) == 0 { // a few weren't found
					continue
				}
				found := "On the shelf"
				switch {
				case it.out:
					found = "Out with a customer"
				case it.broken:
					found = "In the workshop"
				case it.line.category == "Concrete and compaction" || it.line.category == "Ladders and access":
					found = "In the yard"
				}
				if err := s.form(counter("north"), it.name, "count", map[string]string{"stocktake": stocktake.Format("Jan 2006"), "found": found}); err != nil {
					return s.n, err
				}
			}
		}
	}
	return s.n, nil
}

// form processes a "-> here" form at a name, a minute or two after the last.
func (s *seeder) form(by, at, form string, f map[string]string) error {
	s.at = s.at.Add(time.Duration(1+rand.IntN(3)) * time.Minute)
	es, err := s.t.Submit(at, form, "", f, by, s.at)
	if err != nil {
		return fmt.Errorf("%s: %s %s: %w", by, at, form, err)
	}
	s.n += len(es)
	return nil
}

func shuffled[T any](xs []T) []T {
	out := append([]T(nil), xs...)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
