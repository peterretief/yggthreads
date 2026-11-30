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

The second example is a building company, `bco`, with more to it:

| Processed at | Form | Goes into |
| --- | --- | --- |
| the top | Start company | `bco` |
| `bco` | Start project, Add subcontractor | `bco.p1`, `bco.plumbco` (two kinds under one name) |
| `bco.p1` | Add building | `bco.p1.a` |
| `bco.p1.a` | Add floor, Inspection (passed/failed) | `bco.p1.a.f1` |
| `bco.p1.a.f1` | Add unit, Order materials (cost) | `bco.p1.a.f1.u2` |
| `bco.p1.a.f1.u2` | Report snag, Assign, Fixed, Sign off, Reopen | `bco.p1.a.f1.u2.s-1001` |

- **A workflow:** a snag is reported, assigned, fixed, then signed off or
  reopened and assigned again (`only_if` with `a|b`, `sets`).
- **Across the tree:** Assign picks a subcontractor (a `ref` field) and
  sends a copy of the entry to their thread (`also`), and Fixed, Sign off
  and Reopen follow it there (`also` from the snag's `assigned_to`). The
  subcontractor's page is their queue, each item with its snag's status now.
  A copy never changes the state of the name it lands in.
- **Totals up the tree:** a number field marked `total` (the cost) adds up
  at every level, unit to company; snags are counted by status at every
  level too, both from the index.

The third example is a signs network, `signs` (`apps/signs.forms`): the
electronic signs yggsigns runs, with each sign's history as its thread.

| At | Forms processed there | Make or write into |
|---|---|---|
| the top | Start a signs network | `signs` |
| `signs` | Add owner, Add technician | `signs.greenfield`, `signs.tech-mokoena` |
| `signs.greenfield` | Add site | `signs.greenfield.gate` |
| `signs.greenfield.gate` | Add sign, Send a message | `signs.greenfield.gate.board` |
| `...gate.board` | Send (here), The sign answered, Add/Remove a route, Add a panel, Send to a panel, Report a fault, Assign, Reopen, Close | the sign, `...board.panel-1`, `...board.f-1001` |
| `...board.f-1001` | Fixed (the technician) | the fault |

- **Roles:** the signage admin runs it all; each owner's admin runs their
  owner; a sign's user sends to that sign only; the YggSign box at a site
  (or the servers, for signs with their own modem) records each sign's
  answer; technicians fix the faults given to them, and can't send.
- **What's on a sign now** is its state: the last message (`showing`) and
  whether it was `sent`, `shown`, `error` or `garbled`; its routes are
  `route:VIA` keys.
- `yggthreads seed -examples signs -days 30` makes four invented owners (a
  school, a rail operator, a municipality, a pharmacy) and a month of
  messages, answers and faults.

Only the top has a form to start with. A form that makes a name gives it
its own forms (`gives`), so the whole shape is set once, in `seed.go`.

## Try it

```sh
go build && ./yggthreads seed -patients 200 -projects 2 && ./yggthreads serve
# open http://127.0.0.1:7600
```

Fill in "You are" at the top, then walk the tree, process forms, and
search: in the name you're on and everything under it, or everywhere.

## How it's kept

```
data/x/y/z1/p-1001/
  _thread.jsonl     its thread: one line per entry, only ever added to;
                    the first line made the name (title, when, by whom)
data/_index.sqlite  the search index (SQLite FTS5), built again at start
```

- **Entries are only added**, as a line at the end of the thread, never
  changed or deleted. A line cut short (stopped mid-write) is skipped, and
  an older entry from another box reads in its place by time; a name's state
  (admitted, discharged) is worked out from them.
- **The index is a copy.** Delete it and nothing is lost; `serve` builds it
  from the entries every time it starts.
- **Searching under a name** is a range on the name (`x.y` to `x.y/`), so
  it stays fast however deep the tree goes.

## Kept in yggstore

```
yggthreads serve -keep peers.json      keep the threads in yggstore as well
yggthreads keep -keep peers.json       store what's waiting, now
yggthreads restore -keep peers.json -dir NEW   get every thread back
```

The box keeps its readable threads and index, so it stays fast and works
offline. yggstore keeps the lasting copy: encrypted and split across the
group's machines, through the `yggstore` program (`put`, `get`, `rm`).

- Every entry goes to its top name's outbox (`_outbox/x.jsonl`) before its
  thread. About every minute (`-every`), each outbox is stored as one batch
  and its stub kept in `_kept/x/`.
- While the machines can't be reached, entries wait in the outbox, and the
  page says how many. They're stored when the machines are back.
- Past 32 batches (`-max-batches`), a top name's batches are merged into
  one and the old ones removed, so a restore fetches only a few items.
- **The stubs in `_kept` are the keys.** With them and the group's machines,
  a new or wiped box gets every thread back. Without them, the parts can't
  be read. They're small (160 KB for 1,773 entries); keep a copy off the
  box.

Tried on six local nodes: 1,773 entries restored exactly, with two of the
six nodes down.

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
to another bed, entries from mail, copies between machines, photos.
