---
id: 358
title: "antvet judges the columns a write names"
area: tooling
status: active
tags: [antvet, analyzer, UpdateMany, Upsert, OnConflict, Merge, InTuples]
issues: [853]
related: [83, 175, 232]
changed_by: []
code: [tools/antvet/analyzer/analyzer.go]
tests: [tools/antvet/analyzer/testdata/src/example/writes.go]
---

# 358. antvet judges the columns a write names

**In short:** antvet reports a field of another model in `UpdateMany`, in a conflict written as an argument of `Upsert` or `WithConflict`, in what a merge writes, and in `InTuples`. It leaves alone a conflict held in a variable, and the source columns a merge reads.

## Decision

antvet reported `ant.Set(&Posts.Views, 1)` in an update of users, and said nothing of the same mistake in `UpdateMany`, an upsert, a merge or `ant.InTuples` (#853). These name columns through `ant.F`, `ant.Into` or a `*Conflict`, which the analyzer did not look into.

- A column a write names is of the model written to, wherever the write stands, so it is judged by that model alone. For a merge that is T of its `*Merger[T]`, held in a variable or not.
- A merge's conditions, and the values it writes, may name its source, whose model `*Merger[T]` does not hold. They are not judged: only the first field of `ant.Set`, `ant.Into` and their siblings is.
- A `*Conflict` does not say which model it is for. It is judged where it is written as an argument of `Upsert`, or of `WithConflict` in the options of `InsertMany` and `InsertFrom`.
- `ant.InTuples` is a condition, so a subquery may name its outer query's columns in it, and it is judged where decision 83 judges the others.
- A list written out in the call is read, spread or not and with indexes or without: `[]ant.FieldRef{ant.F(&Posts.Title)}...` names its column as plainly as `ant.F(&Posts.Title)` does. One held in a variable or returned by a function is not followed.

Rejected:

- Following a conflict or a list of fields through a variable: decision 175 follows queries because filters are built up in steps, which conflicts seldom are.
- Judging `ant.OnConflict` by the first model it names: a conflict that is all of one wrong model would pass.
