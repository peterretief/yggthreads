# yggthreads: names as the database (proof of concept)

A tree of names is the database. Each name is a thread of entries; each
entry is a form processed one level up, written once and never changed.
An index built from the entries makes any name, and everything under it,
quick to search.

The example is a hospital: hospital `x`, ward `x.y`, bed `x.y.z`, and a
patient admitted to that bed is `x.y.z.p-1001`.

| Processed at | Form | Goes into |
| --- | --- | --- |
| the top | Open hospital | `x` |
| `x` (hospital) | Open ward | `x.y` |
| `x.y` (ward) | Add bed | `x.y.z1` |
| `x.y.z1` (bed) | Admit patient (one at a time) | `x.y.z1.p-1001`, new |
| `x.y.z1` (bed) | Procedure, Discharge (while admitted) | `x.y.z1.p-1001`'s thread |

Only the top has a form to start with. A form that makes a name gives it
its own forms (`gives`), so the whole shape is set once, in `seed.go`.

## Try it

```sh
go build && ./yggthreads seed -patients 200 && ./yggthreads serve
# open http://127.0.0.1:7600
```

Fill in "You are" at the top, then walk the tree, process forms, and
search: in the name you're on and everything under it, or everywhere.

## How it's kept

```
data/x/y/z1/p-1001/
  _node.json        the name: title, made when, by whom, from where
  _forms/           the forms processed here (for its children)
  _entries/         its thread: one read-only .json per entry, by time
data/_index.sqlite  the search index (SQLite FTS5), built again at start
```

- **Entries are only added**, never changed or deleted; a name's state
  (admitted, discharged) is worked out from them.
- **The index is a copy.** Delete it and nothing is lost; `serve` builds it
  from the entries every time it starts.
- **Searching under a name** is a range on the name (`x.y` to `x.y/`), so
  it stays fast however deep the tree goes.

## Measured

On the desktop, 2,000 patients (21,349 entries): seed 3.6 s, index built
in 3.9 s; searches 1 to 13 ms (all of it, a ward, a bed, a form, a person,
words); the 20 newest entries under a ward of 10,688 in about 40 ms.

## Why: yggstore's database problem

yggstore keeps data as encrypted 6+4 parts, which suits files written once.
A database file that changes in place doesn't fit. Here nothing changes in
place: every entry is a small file written once, two copies merge by
taking both, and each machine builds its own index. If this works well, the
entries go into yggstore storage instead of a plain folder.

Not in the proof of concept: sign-in and who may do what, moving a patient
to another bed, entries from mail, copies between machines.
