// yggthreads: a proof of concept. Names in a tree (x, x.y, x.y.z) are the
// database: each name is a thread of entries, each entry a form processed
// at the level above, written once and never changed; an index built from
// the entries makes any name, and everything under it, quick to search.
//
//	yggthreads seed  [-dir DIR] [-patients N]   the example hospital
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

  yggthreads seed  [-dir DIR] [-patients N]   make the example hospital
  yggthreads serve [-dir DIR] [-listen ADDR]  open it in a browser
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	dir := fs.String("dir", "data", "the tree's folder")
	patients := fs.Int("patients", 200, "seed: how many patients to admit")
	listen := fs.String("listen", "127.0.0.1:7600", "serve: where the page is")
	fs.Parse(os.Args[2:])
	t := &Tree{Root: *dir}
	if err := run(os.Args[1], t, *patients, *listen); err != nil {
		fmt.Fprintln(os.Stderr, "yggthreads:", err)
		os.Exit(1)
	}
}

func run(cmd string, t *Tree, patients int, listen string) error {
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
