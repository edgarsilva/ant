---
id: 284
title: "Today is the UTC date on MySQL and MariaDB"
area: queries
status: active
tags: [Today, UTC_DATE, CURRENT_DATE, time-zone, utc]
issues: [637]
related: [268]
changed_by: []
code: [query_cond.go, qb/qb.go, dialect/syntax.go, dialect/render.go, dialect/mysql/mysql.go]
tests: [tests/conformance/querying/dates_test.go]
---

# 284. Today is the UTC date on MySQL and MariaDB

**In short:** `Today` compares with `UTC_DATE()` on MySQL and MariaDB, the clock ant stores times on.

## Decision

ant stores times in UTC, and `Today` compared them with `CURRENT_DATE`, which MySQL and MariaDB take from the session's time zone. With a session in New York, a row written in the evening was not of today (#637). `qb.CurrentDate` is now the current date, and `Syntax.CurrentDate` is how a dialect writes it, as `Syntax.Now` is for `qb.Now`.

PostgreSQL keeps `CURRENT_DATE`. A `timestamptz` is converted to the session's time zone by the cast to a date, so both sides are on one clock there. A column given the type `timestamp`, which has no zone, is not converted, and `Today` on it still depends on the session's time zone.

## Alternatives

- **Convert the column to the session's zone.** The date would then be the one a user of that session expects, but the answer would depend on a setting of the connection, and `CONVERT_TZ` needs time zone tables the server may not have.
