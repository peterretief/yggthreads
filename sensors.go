package main

// Sensors: fall sensors and pendants behind a 4G modem in plain TCP mode,
// the way the signs' USR-G771 modems work (see YGGSIGNS docs/g771-setup.md).
// The modem keeps one connection open to here, sends its registration code
// when it connects, "HB" after a minute with nothing else sent, and passes
// the sensor's serial lines through:
//
//	FALL        a fall: a "Fall detected" alarm at the sensor's client
//	HELP        a pendant's button: a Panic alarm there
//	BAT 40      the battery, in per cent
//	anything    written in the sensor's thread as it came
//
// The code is the sensor's barcode field (Modem registration code), so a
// sensor is found the way a scanned label is. A sensor silent for -sensor-idle
// is offline, and online again when it's heard from. Only changes are
// written: a heartbeat is not an entry.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/peterretief/yggthreads/threads"
)

// SensorGateway is who the gateway's entries are by: give this person the
// sensors role at the company.
const SensorGateway = "Sensor gateway"

type sensors struct {
	t    *threads.Tree
	ix   *threads.Index
	idle time.Duration
	log  func(string, ...any)
	mu   sync.Mutex
	conn map[string]net.Conn // sensor name: its connection now
}

func serveSensors(ln net.Listener, t *threads.Tree, ix *threads.Index, idle time.Duration) error {
	s := &sensors{t: t, ix: ix, idle: idle, log: log.Printf, conn: map[string]net.Conn{}}
	go s.sweep()
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handle(c)
	}
}

// sweep: a sensor online when the gateway started has idle to connect
// again, or it's offline (nothing else would notice it never came back).
func (s *sensors) sweep() {
	var online []string
	for _, top := range s.t.Children("") {
		for _, name := range s.t.OfKind("device", top) {
			if s.t.State(name)["status"] == "online" {
				online = append(online, name)
			}
		}
	}
	if len(online) == 0 {
		return
	}
	time.Sleep(s.idle)
	for _, name := range online {
		s.mu.Lock()
		_, here := s.conn[name]
		s.mu.Unlock()
		if !here && s.t.State(name)["status"] == "online" {
			s.log("sensors: %s hasn't connected since the gateway started", name)
			if err := s.submit(name, "offline", "", map[string]string{"why": "not heard from since the server started"}); err != nil {
				s.log("sensors: %s: %v", name, err)
			}
		}
	}
}

// submit processes a form as the gateway, and indexes what it wrote.
func (s *sensors) submit(at, form, target string, f map[string]string) error {
	es, err := s.t.Submit(at, form, target, f, SensorGateway, time.Now())
	if len(es) > 0 && s.ix != nil {
		if err2 := s.ix.Add(es...); err == nil {
			err = err2
		}
	}
	return err
}

// find is the sensor with this registration code, under any top name.
func (s *sensors) find(code string) (string, bool) {
	for _, top := range s.t.Children("") {
		if name, ok := s.t.Find(top, code); ok && s.t.KindOf(name) == "device" {
			return name, true
		}
	}
	return "", false
}

func (s *sensors) handle(c net.Conn) {
	defer c.Close()
	from := c.RemoteAddr().String()
	// The registration code: the first thing sent, alone or ending a line.
	c.SetReadDeadline(time.Now().Add(20 * time.Second))
	buf := make([]byte, 512)
	n, err := c.Read(buf)
	if err != nil {
		s.log("sensors: %s sent nothing: %v", from, err)
		return
	}
	first, rest, _ := bytes.Cut(buf[:n], []byte("\n"))
	code := strings.TrimSpace(string(first))
	name, ok := s.find(code)
	if !ok {
		s.log("sensors: a connection from %s was closed: sent %q, which is no sensor's code", from, short(code))
		return
	}
	if st := s.t.State(name)["status"]; st == "retired" {
		s.log("sensors: %s (%s) is out of use; closed", name, from)
		return
	}
	s.mu.Lock()
	if old := s.conn[name]; old != nil {
		old.Close() // the modem came back on a new connection
	}
	s.conn[name] = c
	s.mu.Unlock()
	s.log("sensors: %s connected from %s", name, from)
	s.seen(name, from)

	why := "connection closed"
	pending := append([]byte(nil), rest...)
	for {
		for {
			pending = bytes.TrimLeft(pending, "\r\n")
			for bytes.HasPrefix(pending, []byte("HB")) { // heartbeats, between lines
				pending = bytes.TrimLeft(pending[2:], "\r\n ")
			}
			line, after, found := bytes.Cut(pending, []byte("\n"))
			if !found {
				break
			}
			pending = after
			s.line(name, strings.TrimSpace(string(line)))
		}
		if len(pending) > 4096 {
			pending = nil // no newline in 4 KB: not a sensor's line
		}
		c.SetReadDeadline(time.Now().Add(s.idle))
		n, err := c.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			s.seen(name, from)
		}
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				why = "nothing heard for " + s.idle.String()
			}
			break
		}
	}
	s.mu.Lock()
	current := s.conn[name] == c
	if current {
		delete(s.conn, name)
	}
	s.mu.Unlock()
	if current { // not when it has come back on another connection already
		s.log("sensors: %s went away (%s)", name, why)
		if s.t.State(name)["status"] == "online" {
			if err := s.submit(name, "offline", "", map[string]string{"why": why}); err != nil {
				s.log("sensors: %s: %v", name, err)
			}
		}
	}
}

// seen: heard from it, so it's online.
func (s *sensors) seen(name, from string) {
	switch s.t.State(name)["status"] {
	case "waiting", "offline":
		if err := s.submit(name, "online", "", map[string]string{"from": from}); err != nil {
			s.log("sensors: %s: %v", name, err)
		}
	}
}

// line is one line from the sensor. Every line but a heartbeat goes into
// its thread; a fall or a press also raises an alarm at its client.
func (s *sensors) line(name, line string) {
	if line == "" || line == "OK" {
		return
	}
	n, _ := s.t.Node(name)
	client := threads.Parent(name)
	word, arg, _ := strings.Cut(line, " ")
	said := short(line)
	var err error
	switch strings.ToUpper(word) {
	case "FALL":
		err = s.alarm(client, "fall", map[string]string{"what": "Fall", "sensor": n.Title})
		said = "FALL: alarm raised"
	case "HELP":
		err = s.alarm(client, "panic", map[string]string{"what": "Panic", "note": "Pressed on " + n.Title})
		said = "HELP: alarm raised"
	case "BAT":
		level := strings.TrimSuffix(strings.TrimSpace(arg), "%")
		if _, e := strconv.ParseFloat(level, 64); e == nil {
			if err := s.submit(name, "battery", "", map[string]string{"level": level}); err != nil {
				s.log("sensors: %s: %v", name, err)
			}
			return
		}
	}
	if err != nil {
		s.log("sensors: %s said %q: %v", name, short(line), err)
		said = short(line) + ": no alarm raised (" + err.Error() + ")"
	}
	if err := s.submit(name, "said", "", map[string]string{"said": said}); err != nil {
		s.log("sensors: %s: %v", name, err)
	}
}

// alarm raises one at the client; an alarm open there already is the
// one the control room is on, so it's noted in the sensor's thread instead.
func (s *sensors) alarm(client, form string, f map[string]string) error {
	label := "a" + time.Now().Format("20060102-150405")
	if s.t.Exists(threads.Child(client, label)) {
		label += fmt.Sprintf("-%d", time.Now().Nanosecond()%1000)
	}
	return s.submit(client, form, label, f)
}

func short(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

// pretendSensor is a modem and sensor for trying it without one: it
// connects to addr, sends code, a heartbeat after quiet, and each line
// typed (fall, help, bat 40) in capitals.
func pretendSensor(addr, code string, heartbeat time.Duration, in *os.File) error {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Write([]byte(code)); err != nil {
		return err
	}
	fmt.Printf("connected to %s as %s. Type fall, help, bat 40 or anything; Ctrl-D to stop.\n", addr, code)
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return nil
			}
			if _, err := c.Write([]byte(strings.ToUpper(strings.TrimSpace(l)) + "\n")); err != nil {
				return err
			}
		case <-time.After(heartbeat):
			if _, err := c.Write([]byte("HB")); err != nil {
				return err
			}
		}
	}
}
