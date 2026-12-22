---
id: 270
title: "Date predicates refuse Unix integer columns"
area: queries
status: active
tags: [Past, Future, Today, UnixTime, UnixMilli, ErrUnsupported]
issues: [623]
related: [216, 268]
changed_by: []
code: [query_cond.go]
tests: [tests/conformance/querying/dates_test.go]
---

# 270. Date predicates refuse Unix integer columns

**In short:** `Past`, `Future`, and `Today` return `ErrUnsupported` before running SQL on `UnixTime` or `UnixMilli` columns.

## Decision

Comparing an epoch integer to a SQL clock expression can match the wrong rows, including on a delete. The date helpers refuse these fields, including pointer and `sql.Null` forms. Use a cutoff of the field's type with `Lt` or `Gt`, or use `Gte` and `Lt` with the start of the day and the start of the next day. A typed cutoff makes the clock, precision, and day boundary explicit.
