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
- The example (`yggthreads seed -examples signs`) has four invented owners
  (a school, a rail operator, a municipality, a pharmacy) and a month of
  messages, answers and faults.

The fourth example is an equipment rental company, `eh` (`apps/rental.forms`):
tools and PC equipment, each item with a barcode label.

| At | Forms processed there | Make or write into |
|---|---|---|
| the top | Start a rental company | `eh` |
| `eh` | Open a branch, Add a customer | `eh.north`, `eh.c-001` |
| `eh.north` | Add an item (with its barcode) | `eh.north.i100001` |
| `...i100001` | Rent out, Check in, Wipe data, Safety check, Send for repair, Back from repair, Count (stock take), New label, Write off | the item itself |
| `eh.c-001` | Note | the customer |

- **The item's thread is its whole life**, and its state is where it is
  now: in, out (to whom, due when), in repair, written off. Each branch
  counts its stock by state, and the money adds up the tree: what the
  stock cost, what it earned, repairs.
- **Rent out and Check in go into the customer's thread too**, so a
  customer's page shows what they have now and everything they've hired.
- **Barcodes:** a `barcode` field is what's on the label. No two names under
  one top name may have the same one; New label replaces it.
- **Scanning:** every page of the company has a scan box. A USB or Bluetooth
  scanner types the code and presses Enter: the item opens. Or choose a form
  under "Then", fill its boxes once, and scan item after item: rent five
  laptops to one customer, check a returned order in, or count stock (the
  box then lists what's still to scan here). Phones and Macs whose browser
  reads barcodes (Chrome on Android, Safari) get a Camera button; the camera
  needs the page on https or 127.0.0.1.
- **Labels:** Print labels gives A4 sheets of 3 × 8 labels (70 × 37 mm),
  Code 128, for everything at or under the page you're on.
- The example (`yggthreads seed -examples rental`) has two branches, 176
  items, 16 customers and 120 days of hires.

Not in it yet: moving an item to another branch, invoices, overdue
reminders by mail, one contract for several items.

The fifth example is panic buttons for an armed-response company, `guard`
(`apps/panic.forms`): a client presses Panic, Medical or Fire on their
phone, and the control room sees it at once.

| At | Forms processed there | Make or write into |
|---|---|---|
| the top | Start a security company | `guard` |
| `guard` | Add a patrol area | `guard.north` |
| `guard.north` | Add a client (address, phone, code word, duress word, notes for officers) | `guard.north.c-001` |
| `...c-001` | Raise an alarm, Cancel: we're safe, Note | `...c-001.a20261206-164928` |
| `...a20261206-164928` | Take it, Send an officer, On scene, Close | the alarm itself |

- **The alarm's thread is its whole story, with times:** pressed, the
  control room's call, who was sent, when they got there, how it ended.
- **One open alarm per client** (one at a time), and a client can raise and
  cancel but not send officers: the client role processes forms only at
  their own place.
- **The client's phone:** `/button?as=Mrs%20Pillay#guard.north.c-001`.
  Three big buttons, pressed and held for 1.5 s so a pocket can't send
  them; then the alarm's progress, live ("Unit 3 is on the way"), and a
  Cancel that asks for the code word.
- **The control room:** `/board?as=Controller%20Jacobs#guard`. Every open
  alarm with a running clock, the client's address, phone and notes, and the
  forms as buttons. A new alarm flashes the screen and beeps (after "Turn
  sound on") until someone takes it. A cancel is checked against the
  client's words: the duress word shows as "treat as real, send help".
- Both pages ask the server every 2 to 3 seconds. Officers use the board
  too, or the usual page.
- The example (`yggthreads seed -examples panic`) has three areas, 24
  clients and a month of closed alarms (49), so the board starts quiet.

Not in it yet: the phone's location, a push to officers' phones, real
sign-in (the `as=` in the link is taken on trust, as everywhere here).

**Fall sensors.** A client can have sensors (Add a sensor): a fall sensor on
the ceiling (a radar module) or a pendant. Each sits behind a USR-G771 4G
modem in plain TCP mode, set up as for the signs (YGGSIGNS
`docs/g771-setup.md`), with its own registration code, dialling
`serve -sensors :7072`. The fall is detected on the device itself: a
pendant's accelerometer sees free fall, an impact, then stillness, beeps
for about 30 seconds so the person can say they're fine, and only then
sends a line. The radar module decides "fall" itself the same way. The
gateway takes the sensor's serial lines:

| Line | What happens |
|---|---|
| `FALL` | a "Fall detected" alarm at the client, on the board at once |
| `HELP` | a pendant's button: a Panic alarm |
| `BAT 40` | its battery; under 20% shows on the board |
| anything else | written in the sensor's thread |

The modem's `HB` heartbeat isn't written anywhere. A sensor silent for 5
minutes (`-sensor-idle`) is offline, which the board shows at the top, and
online again when heard from. A fall while an alarm is open there is noted
in the sensor's thread, not raised twice. The gateway's entries are by
"Sensor gateway", who needs the sensors role at the company.

Try it without hardware (Mrs Ellis, in the example, has a bathroom sensor
and a pendant):

```sh
./yggthreads serve -sensors 127.0.0.1:7072
./yggthreads sensor -code G771-DEMO-ELLIS-BATHROOM     # then type: fall
```

The demo codes are short and guessable; a real sensor's code should be long
and random, as a sign's is.

**Armed and ready.** A client arms (Away, or Night: doors only) and disarms
from their phone or a keypad sensor (`ARM AWAY`, `ARM NIGHT`, `DISARM`).
Door contacts say `OPEN` and `CLOSED`, motion sensors `MOTION`. A door
opened while armed, or movement while armed away, raises an Intruder alarm;
panic, medical, fire and falls are raised armed or not. The status report,
`/status?as=Controller%20Jacobs#guard`, lists every client: armed or not,
since when and by whom; ready, or not ready and why (a door open, a sensor
offline or never connected, a battery low); their sensors; their last alarm
and last test. Problems first, live, and it prints.

`serve -pretend` brings the sensors whose codes start `G771-DEMO` online
with pretend modems, and the demo page then has buttons to make each one
speak (Fall, Open, Movement, Arm away...).

**Showing it to a room:** `/demo?as=Owner%20Botha#guard` (any app:
`/demo?as=Owner%20Abrahams#it`) lists everyone with
a role, each with a QR code and a short link (`/p/mrs-pillay`). Scanning
one opens that person's page: a client's big buttons, or the control
room's board. Behind a password (`YGGTHREADS_PASSWORD`), the codes carry a
key that stands for it once and leaves a cookie, so phones don't ask.

The sixth example is an IT equipment rental company, `it`
(`apps/itrental.forms`): laptops, desktops, screens, projectors, printers
and networking, hired by the day, week or month, and leased to businesses.

| name | kind | its forms |
|---|---|---|
| `it` | company | Add a customer, Add a unit |
| `it.c-001` | customer | New hire (quote), New lease, Onsite IT support, Note |
| `it.c-001.h-001` | hire | Rental schedule signed, Payment cleared, Units tested and packed, Collected or delivered, Extend, Damage loss or theft, All returned, Inspected deposit refunded, Cancel |
| `it.c-007.l-001` | lease | Debit order run, End the lease |
| `it.it-lt-001` | unit | Give out, Check in, Tested wiped and cleaned, Out on a lease, Back from a lease, repairs, count, write off |

- A hire goes in order: quote, signed rental schedule, payment cleared
  (rental and deposit), packed, out, returned, inspected and the deposit
  refunded less anything kept. Each step waits for the one before, so no
  unit goes out unpaid.
- Giving a unit out (scan it) goes into the hire's thread too, so a hire
  lists the serial numbers that went out on it; checking in sends the unit
  to "to check" until it's wiped and tested.
- The example (`yggthreads seed -examples itrental`, made by
  `gen_itrental_test.go`) has 76 units, 12 customers, 36 hires over three
  months and two leases.

The seventh example is time and billing for someone who works by the hour
for several clients, `jd` (`apps/timebilling.forms`): a made-up consultant,
Jo Daniels Consulting, with six made-up clients.

| name | kind | its forms |
|---|---|---|
| `jd` | practice | Add a client, Change your details |
| `jd.hwt` | client | Add a contract, Make an invoice, Note |
| `jd.hwt.k1` | contract | Log time, Change the rate, End the contract |
| `jd.hwt.k1.t0001` | time | Bill, Take off the invoice, Don't bill |
| `jd.hwt.inv-01` | invoice | Sent, Paid, Cancel |

- Every piece of time is a name of its own, so it's billed exactly once:
  an invoice marks each piece billed on it, and its thread lists them.
- `/time?as=Jo%20Daniels#jd`: log time (client, date, activity, billable
  and non-billable hours, what you did) and see the week against budget.
- `/invoice?as=Jo%20Daniels#jd.hwt`: the client's unbilled time in a
  period, grouped by activity and rate, made into a numbered invoice
  (HWT04/26); `#jd.hwt.inv-01` is the invoice laid out to print, with
  Sent, Paid, and Cancel (which frees its time to be billed again).
- `/hours?as=Jo%20Daniels#jd`: time not invoiced, invoices not sent and
  payments waiting; each client's hours in a month, week by week, against
  their budget; prepaid hours left; the tax year's income by month and
  client with a tax estimate.
- The example (`yggthreads seed -examples timebilling`, made by
  `gen_timebilling_test.go`) has four months of time and 15 invoices.

Only the top has a form to start with; the kinds in an app's `.forms` file
say which forms each name below it has.

## The examples are threads

Each example is kept as the threads themselves, in `examples/NAME/`, exactly
as they'd be in any tree (`examples/rental/eh/north/i100001/_thread.jsonl`),
and built into the program. `yggthreads seed` takes them in, moved forward
in whole days so the newest entry is today: rentals due next week stay due
next week. Each example's top name can only be taken in once.

```sh
./yggthreads seed                       # all seven
./yggthreads seed -examples rental      # or some: hospital, building, signs, rental, panic, itrental, timebilling
```

To change an example, change its threads (or make it in the page and copy
the folder in).

## Try it

Needs Go 1.25 or later.

```sh
git clone https://github.com/peterretief/yggthreads && cd yggthreads
go build && ./yggthreads seed && ./yggthreads serve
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

On the desktop, 2,000 patients (21,349 entries, made by `yggthreads workload
-patients 2000`, the one example still made by code, to any size): seed 3.6 s, index built
in 3.9 s; searches 1 to 13 ms (all of it, a ward, a bed, a form, a person,
words); the 20 newest entries under a ward of 10,688 in about 40 ms.

## Why: yggstore's database problem

yggstore keeps data as encrypted 6+4 parts, which suits files written once.
A database file that changes in place doesn't fit. Here nothing changes in
place: every entry is a small file written once, two copies merge by
taking both, and each machine builds its own index. If this works well, the
entries go into yggstore storage instead of a plain folder.

Not in the proof of concept: real sign-in (the page believes the name you
type in "You are"; roles are checked against it), moving a patient to
another bed, entries from mail, copies between machines, photos. To put the
page where others can reach it, set `YGGTHREADS_PASSWORD` so it asks for a
shared password first.

A step-by-step guide to writing your own app is in
[docs/tutorial](docs/tutorial/index.html).

## Licence

AGPL-3.0, the same as [yggstore](https://github.com/peterretief/yggstore).
See [LICENSE](LICENSE).
