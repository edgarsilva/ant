---
id: 349
title: "A row lock that would hold nothing is refused"
area: queries
status: active
tags: [ForUpdate, ForShare, NoWait, SkipLocked, Recursive, FromCTE, From, Union, LocksDerived, ErrUnsupported]
issues: [855]
related: [167]
changed_by: []
code: [dialect/render.go, dialect/syntax.go, dialect/postgres/postgres.go, query.go]
tests: [tests/conformance/querying/locks_test.go, tests/conformance/querying/locks_sqlite_test.go, dialect/lock_test.go]
---

# 349. A row lock that would hold nothing is refused

**In short:** `ForUpdate` and `ForShare` return `ErrUnsupported` on a query whose rows the database would not lock, and a lock on a query inside another one stays.

## Decision

`Recursive(...).ForUpdate()` returned its rows with no error and no lock, so two workers could take the same rows (#855). `FOR UPDATE` stood outside the `WITH`, and PostgreSQL, MySQL and MariaDB don't apply it to what a CTE reads. What each does with a lock written after a SELECT, checked with a second transaction:

| The SELECT reads | PostgreSQL | MySQL, MariaDB |
|---|---|---|
| a table | locks | locks |
| a derived table over a table | locks | no lock |
| a CTE, also inside a derived table | no lock | no lock |
| a derived table over a set operation, as after `Union` | error | no lock |

The renderer refuses the lock where this table says it holds nothing. It is the place that knows both the database and the whole statement. `Syntax.LocksDerived` says that a dialect carries the lock into a derived table, and only PostgreSQL sets it. It names the promise, so a dialect from outside ant that knows nothing of it gets the refusal.

Only the source of the locked SELECT counts, not where that SELECT stands. A locked query on a table inside `From`, `FromCTE` or `InSub` holds its rows on all three databases, and a job queue claims rows that way.

`ForUpdate().Recursive(...)` is refused on every database. PostgreSQL and MariaDB refuse it themselves, and MySQL locks what the recursive step reads. The rows it starts from are held only if that step scans the whole table, as it does with no index on the parent's column.

`q.ForUpdate().Union(other)` is refused on every database too. PostgreSQL and MariaDB return an error for it, and MySQL locks the rows of `other` in place of those of `q`.

`Update` and `Delete` refuse the lock on such a query as `All` does. The write locks its rows itself, so the query needs none.

`Count`, `Exists` and the aggregates leave the lock out, as before, and so does a SQLite transaction that holds the write lock (decision 167).

What raw SQL reads is unknown. `FromRaw` is treated as a derived table, so PostgreSQL still locks what it can there.

## Rejected

- Refusing every lock that isn't on the outermost query of a plain table. It takes away locks that work, such as `SkipLocked` in a subquery.
- Moving the lock into the CTE or the derived table. In a recursive one PostgreSQL and MariaDB refuse it, and with a condition or a limit outside it would lock rows the query doesn't return.
