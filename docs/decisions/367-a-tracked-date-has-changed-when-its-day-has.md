---
id: 367
title: "A tracked date has changed when its day has"
area: tracking
status: active
tags: [change-tracking, Snapshot, date, time, time-zone, SaveChanges]
issues: [917]
related: [92, 304]
changed_by: []
code: [internal/track/snapshot.go, internal/track/pending.go]
tests: [tests/conformance/value_handling/local_days_test.go]
---

# 367. A tracked date has changed when its day has

**In short:** change tracking compares a column declared `date` by what it stores: a time by the day it shows, and a type that converts itself by what its `Value` gives. Every other time is still compared by its instant.

## Decision

Decision 92 compares tracked times by their instant, so that a time in another zone is no change. Decision 304 then stored in a `date` the day a time shows. The same instant can show another day in another zone, so `SaveChanges` saw no change and kept the old day, with no error, while `Update` stored the new one (#917).

The tracker now compares such a column as it is stored: two times are the same if they show the same day. This holds for `time.Time`, `*time.Time`, `sql.NullTime`, `sql.Null[time.Time]` and an array of these, and for rows loaded together. Two NULLs are the same, whatever time is left in them. A field with a `Comparer` still uses that.

A `driver.Valuer` of another type is compared by what `Value` gives, since it may not store the day its time shows: one that stores the day in UTC has changed from 2 to 3 January when it goes from midnight UTC to 23:00 at UTC-5, though both show 2 January. If it gives a time, the two must be at the same instant and show the same day, because ant puts only some of these in UTC by their day and the driver may convert the rest.

## Consequences

A date is read as midnight in UTC. Code west of UTC that moves it to its own zone in the entity, as `trip.Day = trip.Day.Local()` does, and then saves now stores the day before, as `Update` already did. Before, that save wrote nothing. Convert a copy to show a date, or leave it in UTC.

Another time of the same day is no change for the types of `database/sql` and `time`, so it sends no `UPDATE` and moves no version or `UpdatedAt`. Before, it sent one that stored what the row held. On SQLite, a `date` that an older version stored with a clock keeps it until the day changes; decision 304 has the statement that takes the clock off.

ant goes by the type the model declares. A `date` column that the model doesn't declare as one is compared by its instant.

## Alternatives

- **Compare the time inside every type by its day.** A type that stores the day in UTC would lose edits, and a key of such a type would update another row with no `ErrKeyChanged`.
- **Compare by day only for a list of types, and by instant for the rest.** A type built on `sql.NullTime`, or one that stores the day its time shows, would still keep the old day.
- **Compare both the instant and the day.** It would save the new day too, but still write rows for which nothing stored changes.
- **Compare every time with its zone.** Each `timestamptz` moved to a local zone to show it would be written again, which decision 92 ended.
