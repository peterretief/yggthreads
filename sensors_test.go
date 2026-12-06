package main

import (
	"net"
	"strings"
	"testing"
	"time"
)

func TestSensors(t *testing.T) {
	tr := testTree(t, t.TempDir())
	if _, err := LoadExample(tr, "panic", time.Now()); err != nil {
		t.Fatal(err)
	}
	client := "guard.north.c-003"
	sub := func(at, form, target string, f map[string]string, by string) {
		t.Helper()
		if _, err := tr.Submit(at, form, target, f, by, time.Now()); err != nil {
			t.Fatalf("%s %s: %v", at, form, err)
		}
	}
	sub("guard", "give-role", "", map[string]string{"person": SensorGateway, "role": "sensors"}, "Owner Botha")
	sub(client, "add-sensor", "test-bath", map[string]string{"where": "Bathroom", "type": "Fall sensor (ceiling radar)", "code": "G771-TEST-1"}, "Controller Jacobs")
	sensor := client + ".test-bath"

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s := &sensors{t: tr, idle: 600 * time.Millisecond, log: t.Logf, conn: map[string]net.Conn{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c)
		}
	}()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("waited for %s", what)
	}
	alarms := func() (out []string) {
		for _, c := range tr.Children(client) {
			if tr.KindOf(client+"."+c) == "alarm" && tr.State(client + "." + c)["status"] == "raised" {
				out = append(out, client+"."+c)
			}
		}
		return out
	}

	// A code nobody has: closed, nothing written.
	bad, _ := net.Dial("tcp", ln.Addr().String())
	bad.Write([]byte("G771-NOBODY"))
	bad.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := bad.Read(make([]byte, 1)); err == nil {
		t.Fatal("an unknown code was kept")
	}

	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("G771-TEST-1"))
	wait("online", func() bool { return tr.State(sensor)["status"] == "online" })
	c.Write([]byte("HB"))
	c.Write([]byte("FALL\n"))
	wait("a fall alarm", func() bool { return len(alarms()) == 1 })
	a := alarms()[0]
	if n, _ := tr.Node(a); n.Title != "Fall" {
		t.Fatalf("alarm %s is %q", a, n.Title)
	}
	c.Write([]byte("BAT 15\nFALL\n"))
	wait("battery", func() bool { return tr.State(sensor)["battery"] == "15" })
	wait("the second fall noted", func() bool {
		es := tr.Entries(sensor)
		return strings.Contains(es[len(es)-1].Fields["said"], "no alarm raised")
	})
	if len(alarms()) != 1 {
		t.Fatalf("a second alarm while one is open: %v", alarms())
	}
	// Quiet: offline. Heard again on a new connection: online.
	wait("offline", func() bool { return tr.State(sensor)["status"] == "offline" })
	c.Close()
	c2, _ := net.Dial("tcp", ln.Addr().String())
	defer c2.Close()
	c2.Write([]byte("G771-TEST-1\n"))
	wait("online again", func() bool { return tr.State(sensor)["status"] == "online" })
	var forms []string
	for _, e := range tr.Entries(sensor) {
		forms = append(forms, e.Form)
	}
	if got := strings.Join(forms, " "); got != "add-sensor online said battery said offline online" {
		t.Fatalf("sensor's thread: %s", got)
	}
	// A restarted gateway: a sensor shown online that doesn't connect again
	// goes offline after idle.
	s2 := &sensors{t: tr, idle: 50 * time.Millisecond, log: t.Logf, conn: map[string]net.Conn{}}
	s2.sweep()
	if st := tr.State(sensor)["status"]; st != "offline" {
		t.Fatalf("after a restart with no connection: %s", st)
	}
}

func TestIntruder(t *testing.T) {
	tr := testTree(t, t.TempDir())
	if _, err := LoadExample(tr, "panic", time.Now()); err != nil {
		t.Fatal(err)
	}
	client := "guard.north.c-001"
	s := &sensors{t: tr, idle: time.Minute, log: t.Logf, conn: map[string]net.Conn{}}
	raised := func() int {
		n := 0
		for _, c := range tr.Children(client) {
			if tr.KindOf(client+"."+c) == "alarm" && tr.State(client + "." + c)["status"] == "raised" {
				n++
			}
		}
		return n
	}
	s.line(client+".keypad", "DISARM")
	if tr.State(client)["armed"] != "off" {
		t.Fatalf("keypad DISARM: %v", tr.State(client)["armed"])
	}
	s.line(client+".front-door", "OPEN")
	s.line(client+".lounge", "MOTION")
	if raised() != 0 || tr.State(client + ".front-door")["door"] != "open" {
		t.Fatalf("disarmed: %d alarms, door %s", raised(), tr.State(client + ".front-door")["door"])
	}
	s.line(client+".front-door", "CLOSED")
	s.line(client+".keypad", "ARM NIGHT")
	s.line(client+".lounge", "MOTION") // at home at night: moving about is fine
	if raised() != 0 || tr.State(client)["armed"] != "Night" {
		t.Fatalf("armed night, movement: %d alarms", raised())
	}
	s.line(client+".front-door", "OPEN")
	if raised() != 1 {
		t.Fatalf("door opened while armed night: %d alarms", raised())
	}
}
