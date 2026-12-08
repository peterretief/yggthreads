// yggthreads: a proof of concept. Names in a tree (x, x.y, x.y.z) are the
// database: each name is a thread of entries, each entry a form processed
// at the level above, written once and never changed; an index built from
// the entries makes any name, and everything under it, quick to search.
//
//	yggthreads seed  [-dir DIR] [-examples LIST]   the examples (examples/NAME)
//	yggthreads serve [-dir DIR] [-listen ADDR]  the page, on this machine
//	yggthreads serve -keep PEERS   ... and keep the threads in yggstore
//	yggthreads restore -keep PEERS  get the threads back from yggstore
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"github.com/peterretief/yggthreads/threads"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed page.html labels.html button.html board.html demo.html status.html time.html invoice.html hours.html
var files embed.FS

const usage = `yggthreads: names as the database (a proof of concept)

  yggthreads seed  [-dir DIR] [-examples hospital,building,signs,rental,panic,itrental,timebilling]
                   take in the examples (the threads in examples/NAME): a
                   hospital (x), a building company (bco), a signs network
                   (signs), a tool and PC rental company (eh), an
                   armed-response company (guard), an IT rental company
                   with quotes, hires and leases (it) and a consultant's
                   time and billing (jd), moved
                   forward so their newest entry is today; into a tree that
                   has others already, too
  yggthreads serve [-dir DIR] [-listen ADDR]  open it in a browser
                                (set YGGTHREADS_PASSWORD to ask for a password)
                   [-keep PEERS]  and keep the threads in yggstore, through
                   the yggstore program, PEERS being the group's peer list
                   [-sensors :7072]  and take fall sensors' modems there
                   (see sensors.go; -sensor-idle 5m makes a silent one offline)
  yggthreads sensor -code CODE [-to HOST:7072]  pretend to be a sensor's
                   modem: type fall, help, bat 40
  yggthreads keep -keep PEERS [-dir DIR]     store what's waiting, now
  yggthreads restore -keep PEERS [-dir DIR]  get the threads back from
                   yggstore (the stubs in DIR/_kept are the keys)
  yggthreads workload [-patients N] -out FILE   the hospital's work, to measure with
  yggthreads bench -workload FILE              measure the threads backend on it
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	dir := fs.String("dir", "data", "the tree's folder")
	patients := fs.Int("patients", 200, "workload: how many patients to admit")
	examples := fs.String("examples", strings.Join(Examples(), ","), "seed: which examples to take in")
	listen := fs.String("listen", "127.0.0.1:7600", "serve: where the page is")
	appsDir := fs.String("apps", "apps", "the folder of .forms files")
	out := fs.String("out", "work.jsonl", "workload: where to write it")
	workload := fs.String("workload", "work.jsonl", "bench: the workload to do")
	keep := fs.String("keep", "", "keep the threads in yggstore: the group's peer list (as yggstore put -peers takes)")
	bin := fs.String("yggstore", "yggstore", "keep: the yggstore program")
	every := fs.Duration("every", time.Minute, "keep: how often what's waiting is stored")
	maxBatches := fs.Int("max-batches", 32, "keep: a top name's batches before they're merged into one")
	sensorsAddr := fs.String("sensors", "", "serve: where sensors' modems connect (e.g. :7072); off when empty")
	pretend := fs.Bool("pretend", false, "serve: bring the demo's sensors (codes starting G771-DEMO) online with pretend modems")
	sensorIdle := fs.Duration("sensor-idle", 5*time.Minute, "serve: a sensor silent this long is offline")
	to := fs.String("to", "127.0.0.1:7072", "sensor: where to connect")
	code := fs.String("code", "", "sensor: the registration code to send")
	heartbeat := fs.Duration("heartbeat", time.Minute, "sensor: send HB after this long with nothing typed")
	fs.Parse(os.Args[2:])
	if os.Args[1] == "sensor" { // needs no tree or apps
		if *code == "" {
			fmt.Fprintln(os.Stderr, "yggthreads: -code is needed: the sensor's registration code")
			os.Exit(2)
		}
		if err := pretendSensor(*to, *code, *heartbeat, os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, "yggthreads:", err)
			os.Exit(1)
		}
		return
	}
	apps, err := threads.LoadApps(*appsDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
	t := &threads.Tree{Root: *dir, Apps: apps}
	switch os.Args[1] {
	case "workload":
		err = MakeWorkload(apps, *patients, *out)
	case "bench":
		err = Bench(apps, *workload)
	}
	if os.Args[1] == "workload" || os.Args[1] == "bench" {
		if err != nil {
			fmt.Fprintln(os.Stderr, "yggthreads:", err)
			os.Exit(1)
		}
		return
	}
	var k *threads.Keeper
	if *keep != "" {
		k = &threads.Keeper{T: t, Bin: *bin, Peers: *keep, MaxBatches: *maxBatches, Log: log.Printf}
	} else if os.Args[1] == "keep" || os.Args[1] == "restore" {
		fmt.Fprintln(os.Stderr, "yggthreads: -keep PEERS is needed: the group's peer list")
		os.Exit(2)
	}
	if err := run(os.Args[1], t, k, *every, *examples, *listen, *sensorsAddr, *sensorIdle, *pretend); err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
}

func run(cmd string, t *threads.Tree, k *threads.Keeper, every time.Duration, examples string, listen, sensorsAddr string, sensorIdle time.Duration, pretend bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "keep":
		if err := t.Walk(func(threads.Entry) error { return nil }); err != nil {
			return err
		}
		if err := k.Start(); err != nil {
			return err
		}
		if err := k.Seal(ctx); err != nil {
			return err
		}
		s := k.Status()
		fmt.Printf("%d batches in yggstore, %d entries waiting\n", s.Batches, s.Waiting)
		return nil
	case "restore":
		if err := os.MkdirAll(t.Root, 0o750); err != nil {
			return err
		}
		start := time.Now()
		n, err := k.Restore(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("%d entries back from yggstore into %s, in %v\n", n, t.Root, time.Since(start).Round(time.Millisecond))
		return nil
	case "seed":
		if err := os.MkdirAll(t.Root, 0o750); err != nil {
			return err
		}
		// Into a tree with names already: what's there is read first, so
		// the forms know it (a top name taken already is refused).
		if err := t.Walk(func(threads.Entry) error { return nil }); err != nil {
			return err
		}
		start := time.Now()
		n := 0
		for _, ex := range strings.Split(examples, ",") {
			m, err := LoadExample(t, strings.TrimSpace(ex), start)
			n += m
			if err != nil {
				return err
			}
		}
		fmt.Printf("%d entries in %s, in %v\n", n, t.Root, time.Since(start).Round(time.Millisecond))
		return nil
	case "serve":
		// A new, empty tree is fine: the page's top forms start an app.
		if err := os.MkdirAll(t.Root, 0o750); err != nil {
			return err
		}
		start := time.Now()
		ix, n, err := threads.Build(filepath.Join(t.Root, "_index.sqlite"), t)
		if err != nil {
			return err
		}
		defer ix.Close()
		built := time.Since(start)
		log.Printf("index built from %d entries in %v", n, built.Round(time.Millisecond))
		kept := make(chan struct{})
		if k != nil {
			if err := k.Start(); err != nil {
				return err
			}
			go func() { k.Run(ctx, every); close(kept) }()
			log.Printf("keeping the threads in yggstore, every %v", every)
		} else {
			close(kept)
		}
		mux := handler(t, ix, n, built, k)
		var h http.Handler = mux
		if pw := os.Getenv("YGGTHREADS_PASSWORD"); pw != "" {
			h = withPassword(pw, h)
			log.Printf("the page asks for a password (YGGTHREADS_PASSWORD)")
		}
		if sensorsAddr != "" {
			ln, err := net.Listen("tcp", sensorsAddr)
			if err != nil {
				return err
			}
			go func() { <-ctx.Done(); ln.Close() }()
			go func() {
				if err := serveSensors(ln, t, ix, sensorIdle); err != nil {
					log.Printf("sensors: %v", err)
				}
			}()
			log.Printf("sensors' modems connect to %s", sensorsAddr)
			if pretend {
				host, port, _ := net.SplitHostPort(sensorsAddr)
				if host == "" || host == "0.0.0.0" || host == "::" {
					host = "127.0.0.1"
				}
				pretendRoutes(mux, t, startPretend(t, net.JoinHostPort(host, port)))
				log.Printf("the demo's sensors (%s…) are online with pretend modems", PretendPrefix)
			}
		} else if pretend {
			return errors.New("-pretend needs -sensors")
		}
		srv := &http.Server{Addr: listen, Handler: h}
		go func() { <-ctx.Done(); srv.Close() }()
		log.Printf("open http://%s", listen)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		<-kept // what's waiting is stored before it stops
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
	return nil
}
