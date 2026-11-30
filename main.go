// yggthreads: a proof of concept. Names in a tree (x, x.y, x.y.z) are the
// database: each name is a thread of entries, each entry a form processed
// at the level above, written once and never changed; an index built from
// the entries makes any name, and everything under it, quick to search.
//
//	yggthreads seed  [-dir DIR] [-patients N] [-projects N]   the examples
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
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed page.html
var files embed.FS

const usage = `yggthreads: names as the database (a proof of concept)

  yggthreads seed  [-dir DIR] [-patients N] [-projects N]   make the examples:
                   a hospital (x) and a building company (bco)
  yggthreads serve [-dir DIR] [-listen ADDR]  open it in a browser
                   [-keep PEERS]  and keep the threads in yggstore, through
                   the yggstore program, PEERS being the group's peer list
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
	patients := fs.Int("patients", 200, "seed: how many patients to admit")
	projects := fs.Int("projects", 2, "seed: how many building projects")
	listen := fs.String("listen", "127.0.0.1:7600", "serve: where the page is")
	appsDir := fs.String("apps", "apps", "the folder of .forms files")
	out := fs.String("out", "work.jsonl", "workload: where to write it")
	workload := fs.String("workload", "work.jsonl", "bench: the workload to do")
	keep := fs.String("keep", "", "keep the threads in yggstore: the group's peer list (as yggstore put -peers takes)")
	bin := fs.String("yggstore", "yggstore", "keep: the yggstore program")
	every := fs.Duration("every", time.Minute, "keep: how often what's waiting is stored")
	maxBatches := fs.Int("max-batches", 32, "keep: a top name's batches before they're merged into one")
	fs.Parse(os.Args[2:])
	apps, err := LoadApps(*appsDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
	t := &Tree{Root: *dir, Apps: apps}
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
	var k *Keeper
	if *keep != "" {
		k = &Keeper{T: t, Bin: *bin, Peers: *keep, MaxBatches: *maxBatches, Log: log.Printf}
	} else if os.Args[1] == "keep" || os.Args[1] == "restore" {
		fmt.Fprintln(os.Stderr, "yggthreads: -keep PEERS is needed: the group's peer list")
		os.Exit(2)
	}
	if err := run(os.Args[1], t, k, *every, *patients, *projects, *listen); err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
}

func run(cmd string, t *Tree, k *Keeper, every time.Duration, patients, projects int, listen string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "keep":
		if err := t.Walk(func(Entry) error { return nil }); err != nil {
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
		if es, _ := os.ReadDir(t.Root); len(es) > 0 {
			return fmt.Errorf("%s isn't empty; seed starts a new tree", t.Root)
		}
		if err := os.MkdirAll(t.Root, 0o750); err != nil {
			return err
		}
		start := time.Now()
		n, err := Seed(t, patients)
		if err != nil {
			return err
		}
		m, err := SeedBuilding(t, projects)
		if err != nil {
			return err
		}
		n += m
		fmt.Printf("%d entries in %s, in %v\n", n, t.Root, time.Since(start).Round(time.Millisecond))
		return nil
	case "serve":
		if _, err := os.Stat(t.Root); err != nil {
			return errors.New("no tree yet: yggthreads seed makes the example")
		}
		start := time.Now()
		ix, n, err := Build(filepath.Join(t.Root, "_index.sqlite"), t)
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
		srv := &http.Server{Addr: listen, Handler: handler(t, ix, n, built, k)}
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
