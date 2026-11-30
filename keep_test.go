package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// fakeYggstore stands in for the yggstore program: put copies the file
// into a store and writes a stub naming it, get copies it back, rm
// removes it. down makes every call fail, as when the machines are away.
const fakeYggstore = `#!/bin/sh
[ -e "$FAKE_STORE/down" ] && { echo "yggstore put: no peers online"; exit 1; }
case "$1" in
put) f="$4"; id=$(basename "$f").$$; cp "$f" "$FAKE_STORE/$id" && echo "$id" > "$f.ystub" && echo c > "$(dirname "$f")/.$(basename "$f").ystub.challenges.json" ;;
get) cp "$FAKE_STORE/$(cat "$4")" "$3" ;;
rm)  rm "$FAKE_STORE/$(cat "$2")" "$2" "$(dirname "$2")/.$(basename "$2").challenges.json" ;;
esac
`

func TestKeep(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	os.MkdirAll(store, 0o750)
	bin := filepath.Join(dir, "yggstore")
	os.WriteFile(bin, []byte(fakeYggstore), 0o755)
	t.Setenv("FAKE_STORE", store)
	ctx := context.Background()

	tr := testTree(t, dir)
	if _, err := Seed(tr, 5); err != nil {
		t.Fatal(err)
	}
	k := &Keeper{T: tr, Bin: bin, Peers: "peers.json", MaxBatches: 2}
	if err := k.Start(); err != nil {
		t.Fatal(err)
	}
	if err := k.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	give := func(who string) {
		t.Helper()
		if _, err := tr.Submit("x", "give-role", "", map[string]string{"person": who, "role": "viewer"}, "Admin Pillay", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// The machines away: entries wait, and are stored when they're back.
	os.WriteFile(filepath.Join(store, "down"), nil, 0o640)
	give("Away One")
	if err := k.Seal(ctx); err == nil || k.Status().Waiting != 1 {
		t.Fatalf("stored with the machines away: %v %+v", err, k.Status())
	}
	os.Remove(filepath.Join(store, "down"))
	give("Back One")
	if err := k.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	give("Back Two")
	if err := k.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	s := k.Status()
	if s.Waiting != 0 || s.Batches > 2 {
		t.Fatalf("after storing: %+v", s)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "tree", keptDir, removeDir, "*")); len(left) != 0 {
		t.Fatalf("merged-away batches not removed: %v", left)
	}

	// A wiped box with only the stubs gets every thread back.
	fresh := &Tree{Root: filepath.Join(dir, "fresh"), Apps: tr.Apps}
	os.MkdirAll(fresh.Root, 0o750)
	if err := os.CopyFS(filepath.Join(fresh.Root, keptDir), os.DirFS(filepath.Join(tr.Root, keptDir))); err != nil {
		t.Fatal(err)
	}
	k2 := &Keeper{T: fresh, Bin: bin, Peers: "peers.json", MaxBatches: 2}
	if _, err := k2.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	ids := func(t *Tree) []string {
		var out []string
		t.Walk(func(e Entry) error { out = append(out, e.ID); return nil })
		slices.Sort(out)
		return out
	}
	if a, b := ids(tr), ids(fresh); !slices.Equal(a, b) {
		t.Fatalf("restored %d entries, the tree has %d", len(b), len(a))
	}
	if !fresh.Can("Back Two", "read", "x.y") {
		t.Fatal("a role given before the wipe is gone after the restore")
	}
}
