package main

// The hospital example's data (its forms are apps/hospital.forms): hospital
// x, wards y and w with beds z1..z8, and patients admitted over the last
// weeks, each with procedures, all processed through the forms by the
// people given roles to do so, as they would be.

import (
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"math/rand/v2"
	"time"
)

var procedures = []string{"Bloods taken", "Blood pressure", "Temperature", "Medication given", "Wound dressing",
	"X-ray", "ECG", "IV line inserted", "IV line removed", "Physiotherapy", "Doctor's round", "Catheter", "Ultrasound"}

var (
	firsts = []string{"Thandi", "Sipho", "Anna", "Johan", "Lerato", "Pieter", "Naledi", "Ahmed", "Grace", "Kabelo", "Mia", "David", "Zanele", "Ruan", "Fatima", "Themba"}
	lasts  = []string{"Nkosi", "van der Merwe", "Dlamini", "Smith", "Botha", "Mokoena", "Naidoo", "Pillay", "Khumalo", "Jacobs", "Ndlovu", "Fourie"}
	staff  = []string{"Nurse Adams", "Nurse Mthembu", "Nurse Peters", "Dr Govender", "Dr Mahlangu", "Nurse Olivier"}
	why    = []string{"Chest pain", "Fractured hip", "Pneumonia", "Appendicitis", "Diabetes, unstable", "Observation after fall", "Asthma attack", "Kidney infection"}
)

// seeder processes forms one after another, a few minutes apart.
type seeder struct {
	t   *threads.Tree
	at  time.Time
	n   int
	rec func(Work) // if set, given every form processed (yggthreads workload)
}

func (s *seeder) do(by, where, form, target string, f map[string]string) error {
	s.at = s.at.Add(time.Duration(1+rand.IntN(5)) * time.Minute)
	es, err := s.t.Submit(where, form, target, f, by, s.at)
	if err != nil {
		return fmt.Errorf("%s: %s %s %s: %w", by, where, form, target, err)
	}
	s.n += len(es)
	if s.rec != nil {
		s.rec(Work{By: by, At: where, Form: form, Target: target, Fields: f, Time: s.at, Entries: es})
	}
	return nil
}

// Seed makes the hospital and admits `patients` patients.
func Seed(t *threads.Tree, patients int) (int, error) { return seedHospital(t, patients, nil) }

func seedHospital(t *threads.Tree, patients int, rec func(Work)) (int, error) {
	start := time.Now().Add(-time.Duration(patients/4+2) * 24 * time.Hour)
	s := &seeder{t: t, at: start, rec: rec}
	const admin = "Admin Pillay"
	if err := s.do(admin, "", "open-hospital", "x", map[string]string{"hospital": "Example Hospital"}); err != nil {
		return s.n, err
	}
	for _, p := range staff {
		role := "nurse"
		if p[:3] == "Dr " {
			role = "doctor"
		}
		if err := s.do(admin, "x", "give-role", "", map[string]string{"person": p, "role": role}); err != nil {
			return s.n, err
		}
	}
	wards := map[string]string{"y": "Medical", "w": "Surgical"}
	var beds []string
	for _, w := range []string{"y", "w"} {
		if err := s.do(admin, "x", "open-ward", w, map[string]string{"ward": "Ward " + w, "type": wards[w]}); err != nil {
			return s.n, err
		}
		for i := 1; i <= 8; i++ {
			b := fmt.Sprintf("z%d", i)
			if err := s.do(admin, "x."+w, "add-bed", b, map[string]string{"bed": "Bed " + b}); err != nil {
				return s.n, err
			}
			beds = append(beds, "x."+w+"."+b)
		}
	}
	// A ward clerk who may only look, and only at ward y.
	if err := s.do(admin, "x.y", "give-role", "", map[string]string{"person": "Clerk Jacobs", "role": "viewer"}); err != nil {
		return s.n, err
	}
	// Each bed takes patients one after another; the last few stay in.
	start = s.at
	step := time.Since(start) / time.Duration(patients+1)
	someone := func() string { return staff[rand.IntN(len(staff))] }
	for i := range patients {
		bed := beds[i%len(beds)]
		id := fmt.Sprintf("p-%d", 1001+i)
		s.at = start.Add(time.Duration(i) * step)
		name := firsts[rand.IntN(len(firsts))] + " " + lasts[rand.IntN(len(lasts))]
		if err := s.do(someone(), bed, "admit", id, map[string]string{"patient": name, "age": fmt.Sprint(18 + rand.IntN(70)), "reason": why[rand.IntN(len(why))]}); err != nil {
			return s.n, err
		}
		for range 3 + rand.IntN(12) {
			s.at = s.at.Add(time.Duration(30+rand.IntN(240)) * time.Minute)
			notes := ""
			if rand.IntN(3) == 0 {
				notes = []string{"No concerns", "Patient comfortable", "Pain 4/10", "Refused breakfast", "Family visited", "Follow up tomorrow"}[rand.IntN(6)]
			}
			if err := s.do(someone(), bed, "procedure", id, map[string]string{"procedure": procedures[rand.IntN(len(procedures))], "notes": notes}); err != nil {
				return s.n, err
			}
		}
		if i < patients-len(beds) {
			if err := s.do(someone(), bed, "discharge", id, map[string]string{"outcome": []string{"Home", "Home", "Home", "Transferred"}[rand.IntN(4)]}); err != nil {
				return s.n, err
			}
		}
	}
	return s.n, nil
}
