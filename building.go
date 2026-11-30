package main

// The second example's data (its forms are apps/building.forms): a
// building company. More to it than the hospital:
//
//   - several kinds under one name: a company has projects and
//     subcontractors
//   - a workflow: a snag is reported, assigned, fixed, then signed off or
//     reopened (and assigned again)
//   - forms that reach across the tree: assigning a snag sends a copy to the
//     subcontractor's thread, their queue; fixing, signing off and
//     reopening go there too
//   - totals up the tree: material costs add up unit > floor > building >
//     project > company, and open snags are counted at every level
//
//	(top)        Start company                      -> bco
//	bco          Start project, Add subcontractor   -> bco.p1, bco.plumbco
//	bco.p1       Add building                       -> bco.p1.a
//	bco.p1.a     Add floor, Inspection (of a floor) -> bco.p1.a.f1
//	bco.p1.a.f1  Add unit, Order materials (a unit) -> bco.p1.a.f1.u2
//	...f1.u2     Report snag, Assign, Fixed, Sign off, Reopen -> ...u2.s-1001

import (
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"math/rand/v2"
	"time"
)

var trades = []string{"Plumbing", "Electrical", "Tiling", "Painting", "Carpentry"}

var snags = map[string][]string{
	"Plumbing":   {"Tap drips", "Toilet won't flush", "Leak under sink", "Low water pressure in shower", "Geyser not heating"},
	"Electrical": {"Plug point dead", "Light switch loose", "DB trips", "Downlight flickers", "No power to stove"},
	"Tiling":     {"Cracked floor tile", "Grout missing", "Tiles not level", "Chipped wall tile"},
	"Painting":   {"Paint scuffed", "Patchy ceiling", "Paint on window glass", "Damp mark on wall"},
	"Carpentry":  {"Door sticks", "Cupboard door hinge broken", "Skirting loose", "Window frame gap"},
}

// SeedBuilding makes the example company bco: subcontractors, `projects`
// projects with two buildings each, four floors of four units, materials
// ordered, floors inspected, and snags at every step of their workflow.
func SeedBuilding(t *threads.Tree, projects int) (int, error) {
	s := &seeder{t: t, at: time.Now().Add(-90 * 24 * time.Hour)}
	const (
		director  = "Director Mokoena"
		manager   = "Site manager Botha"
		qs        = "QS Naidoo"
		inspector = "Inspector Venter"
	)
	foremen := []string{"Foreman Dlamini", "Foreman Smith"}
	foreman := func() string { return foremen[rand.IntN(2)] }
	do := s.do
	if err := do(director, "", "start-company", "bco", map[string]string{"company": "Example Builders"}); err != nil {
		return s.n, err
	}
	for p, r := range map[string]string{manager: "site-manager", qs: "qs", inspector: "inspector", foremen[0]: "foreman", foremen[1]: "foreman"} {
		if err := do(director, "bco", "give-role", "", map[string]string{"person": p, "role": r}); err != nil {
			return s.n, err
		}
	}
	subs := map[string]string{}
	for i, x := range []struct{ label, name, trade string }{
		{"plumbco", "Flow Plumbing", "Plumbing"}, {"sparks", "Bright Sparks Electrical", "Electrical"},
		{"tilers", "Level Tiling", "Tiling"}, {"paint", "Fresh Coat Painters", "Painting"}, {"wood", "Oak Carpentry", "Carpentry"},
	} {
		if err := do(manager, "bco", "add-subcontractor", x.label, map[string]string{"name": x.name, "trade": x.trade, "phone": fmt.Sprintf("082 555 01%02d", i)}); err != nil {
			return s.n, err
		}
		// Each subcontractor sees their own queue, and nothing else.
		if err := do(director, "bco."+x.label, "give-role", "", map[string]string{"person": x.name, "role": "subcontractor"}); err != nil {
			return s.n, err
		}
		subs[x.trade] = "bco." + x.label
	}
	names := []string{"Riverside Flats", "Hilltop Offices", "Harbour View", "Oak Lane Homes", "Station Square"}
	snagNo := 1001
	for p := 1; p <= projects; p++ {
		pj := fmt.Sprintf("bco.p%d", p)
		if err := do(manager, "bco", "start-project", fmt.Sprintf("p%d", p), map[string]string{"project": names[(p-1)%len(names)], "client": "Client " + string(rune('A'+p-1))}); err != nil {
			return s.n, err
		}
		for _, b := range []string{"a", "b"} {
			bl := pj + "." + b
			if err := do(manager, pj, "add-building", b, map[string]string{"building": "Block " + string(b[0]-32)}); err != nil {
				return s.n, err
			}
			for f := 0; f < 4; f++ {
				fl := fmt.Sprintf("%s.f%d", bl, f)
				if err := do(manager, bl, "add-floor", fmt.Sprintf("f%d", f), map[string]string{"floor": []string{"Ground floor", "First floor", "Second floor", "Third floor"}[f]}); err != nil {
					return s.n, err
				}
				for u := 1; u <= 4; u++ {
					un := fmt.Sprintf("u%d", u)
					if err := do(manager, fl, "add-unit", un, map[string]string{"unit": fmt.Sprintf("Unit %s%d%02d", string(b[0]-32), f, u)}); err != nil {
						return s.n, err
					}
					for range 2 + rand.IntN(5) {
						item := []string{"Cement", "Bricks", "Tiles", "Paint", "Cable", "Pipe", "Timber", "Glass"}[rand.IntN(8)]
						q := 1 + rand.IntN(50)
						if err := do(qs, fl, "order", un, map[string]string{"item": item, "quantity": fmt.Sprint(q),
							"cost": fmt.Sprint(q * (80 + rand.IntN(900))), "supplier": []string{"BuildIt", "Cashbuild", "Builders Warehouse"}[rand.IntN(3)]}); err != nil {
							return s.n, err
						}
					}
					// Snags, each taken some way along its workflow.
					uname := fl + "." + un
					for range rand.IntN(5) {
						trade := trades[rand.IntN(len(trades))]
						what := snags[trade][rand.IntN(len(snags[trade]))]
						sn := fmt.Sprintf("s-%d", snagNo)
						snagNo++
						steps := rand.IntN(6) // 0 reported, 1 assigned, 2 fixed, 3+ closed (4: reopened on the way)
						flow := []struct {
							form string
							f    map[string]string
						}{
							{"report-snag", map[string]string{"what": what, "where": []string{"Kitchen", "Bathroom", "Bedroom", "Lounge"}[rand.IntN(4)], "severity": []string{"Minor", "Minor", "Major", "Urgent"}[rand.IntN(4)]}},
						}
						if steps >= 1 {
							flow = append(flow, struct {
								form string
								f    map[string]string
							}{"assign", map[string]string{"subcontractor": subs[trade]}})
						}
						if steps >= 2 {
							flow = append(flow, struct {
								form string
								f    map[string]string
							}{"fixed", map[string]string{"notes": "Done"}})
						}
						if steps == 4 {
							flow = append(flow,
								struct {
									form string
									f    map[string]string
								}{"reopen", map[string]string{"reason": "Still not right"}},
								struct {
									form string
									f    map[string]string
								}{"assign", map[string]string{"subcontractor": subs[trade], "notes": "Second visit"}},
								struct {
									form string
									f    map[string]string
								}{"fixed", map[string]string{"notes": "Redone"}})
						}
						if steps >= 3 {
							flow = append(flow, struct {
								form string
								f    map[string]string
							}{"sign-off", map[string]string{}})
						}
						for _, st := range flow {
							if err := do(foreman(), uname, st.form, sn, st.f); err != nil {
								return s.n, err
							}
						}
					}
				}
				result := "Passed"
				if rand.IntN(4) == 0 {
					result = "Failed"
				}
				if err := do(inspector, bl, "inspection", fmt.Sprintf("f%d", f), map[string]string{"inspector": inspector, "result": result}); err != nil {
					return s.n, err
				}
			}
		}
	}
	return s.n, nil
}
