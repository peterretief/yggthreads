// yggthreads: a proof of concept. Names in a tree (x, x.y, x.y.z) are the
// database: each name is a thread of entries, each entry a form processed
// at the level above, written once and never changed; an index built from
// the entries makes any name, and everything under it, quick to search.
//
//	yggthreads seed  [-dir DIR] [-patients N] [-projects N]   the examples
//	yggthreads serve [-dir DIR] [-listen ADDR]  the page, on this machine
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
	"time"
)

//go:embed page.html
var files embed.FS

const usage = `yggthreads: names as the database (a proof of concept)

  yggthreads seed  [-dir DIR] [-patients N] [-projects N]   make the examples:
                   a hospital (x) and a building company (bco)
  yggthreads serve [-dir DIR] [-listen ADDR]  open it in a browser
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
	if err := run(os.Args[1], t, *patients, *projects, *listen); err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
}

func run(cmd string, t *Tree, patients, projects int, listen string) error {
	switch cmd {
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
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		srv := &http.Server{Addr: listen, Handler: handler(t, ix, n, built)}
		go func() { <-ctx.Done(); srv.Close() }()
		log.Printf("open http://%s", listen)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
	return nil
}
