package main

// The example: a hospital. Only the top has forms to start with; each form
// that makes a child gives the child its own forms, so the whole shape is
// written here once:
//
//	(top)   Open hospital           -> x
//	x       Open ward               -> x.y
//	x.y     Add bed                 -> x.y.z
//	x.y.z   Admit patient           -> x.y.z.p-1001
//	x.y.z   Procedure, Discharge    -> x.y.z.p-1001's thread

import (
	"fmt"
	"math/rand/v2"
	"time"
)

var procedures = []string{"Bloods taken", "Blood pressure", "Temperature", "Medication given", "Wound dressing",
	"X-ray", "ECG", "IV line inserted", "IV line removed", "Physiotherapy", "Doctor's round", "Catheter", "Ultrasound"}

func hospitalForms() Form {
	admit := Form{
		Name: "admit", Title: "Admit patient", Target: "new", Label: "patient", TitleFrom: "patient",
		OneAtATime: map[string]string{"status": "admitted"},
		Fields: []Field{
			{Name: "patient", Title: "Patient's name", Required: true},
			{Name: "age", Title: "Age", Type: "number"},
			{Name: "reason", Title: "Reason for admission", Type: "long", Required: true},
		},
		Sets: map[string]string{"status": "admitted"},
	}
	procedure := Form{
		Name: "procedure", Title: "Procedure", Target: "child", Label: "patient",
		OnlyIf: map[string]string{"status": "admitted"},
		Fields: []Field{
			{Name: "procedure", Title: "Procedure", Type: "choice", Required: true, Choices: procedures},
			{Name: "notes", Title: "Notes", Type: "long"},
		},
	}
	discharge := Form{
		Name: "discharge", Title: "Discharge", Target: "child", Label: "patient",
		OnlyIf: map[string]string{"status": "admitted"},
		Fields: []Field{
			{Name: "outcome", Title: "Outcome", Type: "choice", Required: true, Choices: []string{"Home", "Transferred", "Deceased"}},
			{Name: "notes", Title: "Notes", Type: "long"},
		},
		Sets: map[string]string{"status": "discharged"},
	}
	bed := Form{
		Name: "add-bed", Title: "Add bed", Target: "new", Label: "bed", TitleFrom: "bed",
		Fields: []Field{{Name: "bed", Title: "Bed", Required: true}},
		Gives:  []Form{admit, procedure, discharge},
	}
	ward := Form{
		Name: "open-ward", Title: "Open ward", Target: "new", Label: "ward", TitleFrom: "ward",
		Fields: []Field{
			{Name: "ward", Title: "Ward's name", Required: true},
			{Name: "type", Title: "Type", Type: "choice", Choices: []string{"Medical", "Surgical", "Maternity", "Children's", "ICU"}},
		},
		Gives: []Form{bed},
	}
	return Form{
		Name: "open-hospital", Title: "Open hospital", Target: "new", Label: "hospital", TitleFrom: "hospital",
		Fields: []Field{{Name: "hospital", Title: "Hospital's name", Required: true}},
		Gives:  []Form{ward},
	}
}

var (
	firsts = []string{"Thandi", "Sipho", "Anna", "Johan", "Lerato", "Pieter", "Naledi", "Ahmed", "Grace", "Kabelo", "Mia", "David", "Zanele", "Ruan", "Fatima", "Themba"}
	lasts  = []string{"Nkosi", "van der Merwe", "Dlamini", "Smith", "Botha", "Mokoena", "Naidoo", "Pillay", "Khumalo", "Jacobs", "Ndlovu", "Fourie"}
	staff  = []string{"Nurse Adams", "Nurse Mthembu", "Nurse Peters", "Dr Govender", "Dr Mahlangu", "Nurse Olivier"}
	why    = []string{"Chest pain", "Fractured hip", "Pneumonia", "Appendicitis", "Diabetes, unstable", "Observation after fall", "Asthma attack", "Kidney infection"}
)

// Seed makes the example hospital x (wards y and w, beds z1..), then
// admits `patients` patients over the last weeks, each with procedures,
// all through the forms as a person would.
func Seed(t *Tree, patients int) (int, error) {
	if err := t.AddForm("", hospitalForms()); err != nil {
		return 0, err
	}
	n := 0
	start := time.Now().Add(-time.Duration(patients/4+2) * 24 * time.Hour)
	at := start
	sub := func(where, form, target string, f map[string]string) error {
		at = at.Add(time.Duration(1+rand.IntN(5)) * time.Minute)
		if _, err := t.Submit(where, form, target, f, staff[rand.IntN(len(staff))], at); err != nil {
			return fmt.Errorf("%s %s %s: %w", where, form, target, err)
		}
		n++
		return nil
	}
	if err := sub("", "open-hospital", "x", map[string]string{"hospital": "Example Hospital"}); err != nil {
		return n, err
	}
	wards := map[string]string{"y": "Medical", "w": "Surgical"}
	var beds []string
	for _, w := range []string{"y", "w"} {
		if err := sub("x", "open-ward", w, map[string]string{"ward": "Ward " + w, "type": wards[w]}); err != nil {
			return n, err
		}
		for i := 1; i <= 8; i++ {
			b := fmt.Sprintf("z%d", i)
			if err := sub("x."+w, "add-bed", b, map[string]string{"bed": "Bed " + b}); err != nil {
				return n, err
			}
			beds = append(beds, "x."+w+"."+b)
		}
	}
	// Each bed takes patients one after another; the last few stay in.
	step := time.Since(start) / time.Duration(patients+1)
	for i := 0; i < patients; i++ {
		bed := beds[i%len(beds)]
		id := fmt.Sprintf("p-%d", 1001+i)
		at = start.Add(time.Duration(i) * step)
		name := firsts[rand.IntN(len(firsts))] + " " + lasts[rand.IntN(len(lasts))]
		if err := sub(bed, "admit", id, map[string]string{"patient": name, "age": fmt.Sprint(18 + rand.IntN(70)), "reason": why[rand.IntN(len(why))]}); err != nil {
			return n, err
		}
		for range 3 + rand.IntN(12) {
			at = at.Add(time.Duration(30+rand.IntN(240)) * time.Minute)
			notes := ""
			if rand.IntN(3) == 0 {
				notes = []string{"No concerns", "Patient comfortable", "Pain 4/10", "Refused breakfast", "Family visited", "Follow up tomorrow"}[rand.IntN(6)]
			}
			if err := sub(bed, "procedure", id, map[string]string{"procedure": procedures[rand.IntN(len(procedures))], "notes": notes}); err != nil {
				return n, err
			}
		}
		if i < patients-len(beds) {
			if err := sub(bed, "discharge", id, map[string]string{"outcome": []string{"Home", "Home", "Home", "Transferred"}[rand.IntN(4)]}); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}
