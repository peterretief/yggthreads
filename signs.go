package main

// The third example's data (its forms are apps/signs.forms): electronic
// signs, as yggsigns runs them, with their history kept as threads.
//
//	(top)                       Start a signs network      -> signs
//	signs                       Add owner, Add technician  -> signs.greenfield, signs.tech-mokoena
//	signs.greenfield            Add site                   -> signs.greenfield.gate
//	signs.greenfield.gate       Add sign, Send a message   -> signs.greenfield.gate.board
//	...gate.board               Send (here), The sign answered, Add a route,
//	                            Add a panel, Send to a panel, Report a fault
//	...gate.board.f-1001        Fixed (the technician)
//
// Who does what: the signage admin runs it all; each owner's admin runs
// their owner; a sign's user sends to it; the YggSign box at a site (or
// the servers, for signs with their own modem) records what each sign
// answered; technicians get the faults given to them, in their queue.
// Names here are invented.

import (
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"math/rand/v2"
	"sort"
	"time"
)

type demoSign struct {
	site, label, title, protocol string
	panels                       []string // titles, top first; none for a one-panel sign
	via                          string
	user                         string   // who sends to it, besides the owner's admin
	says                         []string // what's sent to it
	perDay                       int      // messages a day, about
}

type demoOwner struct {
	label, title, kind, admin string
	sites                     map[string]string // label -> title
	box                       string            // the YggSign box at its sites ("" : the servers)
	signs                     []demoSign
}

var demoOwners = []demoOwner{
	{"greenfield", "Greenfield Primary", "School", "Principal Naidoo",
		map[string]string{"gate": "Main gate", "hall": "School hall"}, "YggSign box Greenfield",
		[]demoSign{
			{"gate", "board", "Gate board", "signs-v1", nil, "serial", "Secretary Smith",
				[]string{"Welcome back!", "Sports day Friday", "School closes 12:00 today", "Parents evening Tuesday 18:00", "Uniform shop open 07:30", "Happy holidays!"}, 2},
			{"hall", "notices", "Hall notice board", "nb300", []string{"Top line", "Middle line", "Bottom line"}, "rs485", "Secretary Smith",
				[]string{"Assembly 08:00", "Choir practice 14:00", "Exams start Monday", "Library closed", "Well done Grade 7!"}, 3},
		}},
	{"northline", "Northline Rail", "Rail", "Station manager Botha",
		map[string]string{"central": "Central station", "parkside": "Parkside station"}, "YggSign box Central",
		[]demoSign{
			{"central", "p1", "Platform 1", "signs-v1", []string{"Next train", "Information"}, "ws", "Announcer Venter",
				[]string{"07:45 to Harbour: on time", "08:05 to Harbour: 5 min late", "08:20 to Airport: on time", "Mind the gap", "08:40 to Harbour: cancelled"}, 10},
			{"central", "p2", "Platform 2", "signs-v1", []string{"Next train", "Information"}, "ws", "Announcer Venter",
				[]string{"07:50 to Hillside: on time", "08:10 to Hillside: 10 min late", "Platform change: use platform 1", "08:30 to Hillside: on time"}, 10},
			{"parkside", "p1", "Platform 1", "signs-v1", nil, "tcp", "Announcer Venter",
				[]string{"Next: 08:00 to Central", "Next: 08:15 to Central", "Trains running late", "Next: 08:30 to Central"}, 8},
		}},
	{"riverside", "Riverside Municipality", "Municipality", "Roads officer Khumalo",
		map[string]string{"oak-road": "Oak Road school zone", "stop-12": "Bus stop 12"}, "",
		[]demoSign{
			{"oak-road", "calmer", "Traffic calmer", "stx-etx", nil, "tcp", "",
				[]string{"SLOW DOWN: SCHOOL ZONE", "40 km/h", "CHILDREN CROSSING"}, 1},
			{"stop-12", "shelter", "Shelter sign", "signs-v1", nil, "ws", "",
				[]string{"Route 7: 3 min", "Route 7: 12 min", "Route 9: 5 min", "Service delays today"}, 6},
		}},
	{"pharmacy", "Corner Pharmacy", "Business", "Owner Jacobs",
		map[string]string{"shop": "Shop window"}, "",
		[]demoSign{
			{"shop", "window", "Window sign", "example-2line", nil, "mqtt", "",
				[]string{"Flu shots today", "Open till 20:00", "Sunscreen 20% off", "Closed Sunday"}, 1},
		}},
}

var faultsSeen = []string{"Dark", "Half the panel dark", "Letters garbled", "Stuck on an old message", "Flickers", "Not answering", "Water inside"}

// SeedSigns makes the example signs network: owners, sites, signs and
// panels, then `days` days of messages, the signs' answers, and faults.
func SeedSigns(t *threads.Tree, days int) (int, error) {
	start := time.Now().Add(-time.Duration(days+1) * 24 * time.Hour)
	s := &seeder{t: t, at: start}
	const (
		admin  = "Signage admin Dlamini"
		server = "Signs server"
	)
	do := s.do
	if err := do(admin, "", "start-network", "signs", map[string]string{"name": "Signs network"}); err != nil {
		return s.n, err
	}
	// The servers answer for signs with their own modem, everywhere.
	if err := do(admin, "signs", "give-role", "", map[string]string{"person": server, "role": "box"}); err != nil {
		return s.n, err
	}
	techs := []string{"signs.tech-mokoena", "signs.tech-smith"}
	for i, n := range []string{"Technician Mokoena", "Technician Smith"} {
		if err := do(admin, "signs", "add-technician", techs[i][6:], map[string]string{"name": n, "phone": fmt.Sprintf("083 555 02%02d", i)}); err != nil {
			return s.n, err
		}
		if err := do(admin, "signs", "give-role", "", map[string]string{"person": n, "role": "technician"}); err != nil {
			return s.n, err
		}
	}

	type live struct {
		name   string // the sign or panel
		sign   string // the sign it's on
		user   string
		says   []string
		perDay int
		box    string
		owner  string
	}
	var all []live
	for _, o := range demoOwners {
		on := "signs." + o.label
		if err := do(admin, "signs", "add-owner", o.label, map[string]string{"owner": o.title, "type": o.kind, "contact": o.admin}); err != nil {
			return s.n, err
		}
		if err := do(admin, on, "give-role", "", map[string]string{"person": o.admin, "role": "owner-admin"}); err != nil {
			return s.n, err
		}
		box := server
		for _, label := range sortedKeys(o.sites) {
			fields := map[string]string{"site": o.sites[label]}
			if o.box != "" {
				fields["box"] = o.box
			}
			if err := do(o.admin, on, "add-site", label, fields); err != nil {
				return s.n, err
			}
			if o.box != "" {
				box = o.box
				if err := do(o.admin, on+"."+label, "give-role", "", map[string]string{"person": o.box, "role": "box"}); err != nil {
					return s.n, err
				}
			}
		}
		for _, sg := range o.signs {
			site := on + "." + sg.site
			name := site + "." + sg.label
			if err := do(o.admin, site, "add-sign", sg.label, map[string]string{"sign": sg.title, "protocol": sg.protocol, "lines": fmt.Sprint(max(1, len(sg.panels)))}); err != nil {
				return s.n, err
			}
			route := map[string]string{"via": sg.via}
			switch sg.via {
			case "serial":
				route["port"], route["box"] = "/dev/ttyUSB0", o.box
			case "rs485":
				route["port"], route["address"], route["box"] = "/dev/ttyUSB1", "01", o.box
			}
			if err := do(o.admin, name, "add-route", "", route); err != nil {
				return s.n, err
			}
			user := sg.user
			if user == "" {
				user = o.admin
			} else if err := do(o.admin, name, "give-role", "", map[string]string{"person": user, "role": "user"}); err != nil {
				return s.n, err
			}
			if len(sg.panels) == 0 {
				all = append(all, live{name, name, user, sg.says, sg.perDay, box, o.admin})
				continue
			}
			for i, p := range sg.panels {
				label := fmt.Sprintf("panel-%d", i+1)
				if err := do(o.admin, name, "add-panel", label, map[string]string{"panel": p, "position": fmt.Sprint(i + 1)}); err != nil {
					return s.n, err
				}
				all = append(all, live{name + "." + label, name, user, sg.says, max(1, sg.perDay/len(sg.panels)), box, o.admin})
			}
		}
	}

	// The days: messages, each answered by the sign; now and then a fault.
	faultNo := 1001
	look := []string{"Red", "Green", "Amber", "White"}
	for d := 0; d < days; d++ {
		if morning := start.Add(time.Duration(d+1)*24*time.Hour + 7*time.Hour); s.at.Before(morning) {
			s.at = morning
		}
		for _, l := range all {
			for range rand.IntN(2*l.perDay + 1) {
				msg := map[string]string{"message": l.says[rand.IntN(len(l.says))], "colour": look[rand.IntN(4)],
					"flash": []string{"No", "No", "Yes"}[rand.IntN(3)], "scroll": []string{"No", "Yes"}[rand.IntN(2)]}
				// Sent at the sign (its user), or to a panel from the sign.
				var err error
				if l.name == l.sign {
					err = do(l.user, l.name, "send-here", "", msg)
				} else {
					err = do(l.user, l.sign, "send-panel", l.name[len(l.sign)+1:], msg)
				}
				if err != nil {
					return s.n, err
				}
				answer := "shown"
				switch r := rand.IntN(40); {
				case r == 0:
					answer = "error"
				case r < 3:
					answer = "garbled" // the box sends it again, and then it's shown
				}
				if err := do(l.box, l.name, "answer", "", map[string]string{"answer": answer}); err != nil {
					return s.n, err
				}
				if answer == "garbled" {
					if err := do(l.box, l.name, "answer", "", map[string]string{"answer": "shown", "detail": "sent again"}); err != nil {
						return s.n, err
					}
				}
			}
		}
		// A fault on some sign, about every third day, taken some way along.
		if rand.IntN(3) == 0 {
			l := all[rand.IntN(len(all))]
			fn := fmt.Sprintf("f-%d", faultNo)
			faultNo++
			what := faultsSeen[rand.IntN(len(faultsSeen))]
			if err := do(l.owner, l.sign, "report-fault", fn, map[string]string{"what": what, "severity": []string{"Minor", "Major", "Dark"}[rand.IntN(3)]}); err != nil {
				return s.n, err
			}
			tech := techs[rand.IntN(len(techs))]
			techName := map[string]string{techs[0]: "Technician Mokoena", techs[1]: "Technician Smith"}[tech]
			steps := rand.IntN(5) // 0 reported, 1 assigned, 2 fixed, 3 closed, 4 reopened and fixed again
			if d > days-3 {
				steps = min(steps, 1) // the last days' faults are still open
			}
			if steps >= 1 {
				if err := do(admin, l.sign, "assign", fn, map[string]string{"technician": tech}); err != nil {
					return s.n, err
				}
			}
			if steps >= 2 {
				if err := do(techName, l.sign+"."+fn, "fixed", "", map[string]string{"notes": "Replaced the power supply"}); err != nil {
					return s.n, err
				}
			}
			if steps == 4 {
				if err := do(l.owner, l.sign, "reopen", fn, map[string]string{"reason": "Dark again this morning"}); err != nil {
					return s.n, err
				}
				if err := do(admin, l.sign, "assign", fn, map[string]string{"technician": tech, "notes": "Second visit"}); err != nil {
					return s.n, err
				}
				if err := do(techName, l.sign+"."+fn, "fixed", "", map[string]string{"notes": "Replaced the controller board"}); err != nil {
					return s.n, err
				}
			}
			if steps >= 3 {
				if err := do(l.owner, l.sign, "close", fn, map[string]string{}); err != nil {
					return s.n, err
				}
			}
		}
	}
	return s.n, nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
