---
id: 356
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

# 356. A row lock that would hold nothing is refused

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

Only the source of the locked SELECT counts, not where that SELECT stands. A locked query on a table inside `From`, `FromCTE` or `InSub` holds its rows on all three databases. On PostgreSQL a job queue claims a row that way in one statement, an `Update` with `InSub` over `Limit(1).ForUpdate().SkipLocked()`. On MySQL and MariaDB that statement runs too, but the `UPDATE` scans the table and waits for a row that another worker holds, though the subquery passed over it.

`From(q.ForUpdate()).ForUpdate()` is taken on every database, since the lock inside is the same one and holds the rows.

`ForUpdate().Recursive(...)` is refused on every database. PostgreSQL and MariaDB refuse it themselves, and what MySQL locks depends on the plan of the recursive step. Checked on MySQL 8.4 with an index on the parent's column: on a table of 3 rows the step scanned the table and held every row, also those outside the tree. On one of 9 rows it used the index and held the child, but not the row it started from. With a limit on `q`, all three databases held only the row they started from.

`From(q.ForUpdate()).Recursive(...)` stays. The lock is on `q` alone, says so, and holds `q`'s rows but not those the recursion adds.

To hold a whole tree, read its keys and then lock them with `Where(In(...)).ForUpdate()`. Another transaction can add to the tree between the two, so read it again under the lock where that matters.

`q.ForUpdate().Union(other)` is refused on every database too. PostgreSQL and MariaDB return an error for it, and MySQL locks the rows of `other` in place of those of `q`. With a limit, `q` becomes a derived table of its own, and its lock holds its rows on all three, so that stays. `q.Union(other.ForUpdate())` stays as it was: MySQL and MariaDB lock the rows of `other`, as it says, and PostgreSQL returns its own error.

ant itself reads the first model of a `RIGHT` or `FULL` join from a derived table when the model has a filter, such as a soft delete. MySQL and MariaDB then locked the joined model's rows and not the query's own, so the lock is refused there. It reads the joined model the same way when that one has the filter, and then the joined rows, which such a join always returns, were the ones left unlocked, so that is refused too. PostgreSQL refuses it on every such join.

`Update` and `Delete` refuse the lock on such a query as `All` does. The write locks the rows it changes, but the query picks them before that without a lock, so another transaction can change them in between, which the lock was asked to prevent.

`Count`, `Exists` and the aggregates leave out the lock of the query itself, as before, but not one inside it: `q.ForUpdate().Union(other).Count()` returns the error. A SQLite transaction that holds the write lock leaves it out too (decision 167).

The error is `ErrUnsupported` on every database, also for the forms that none of them locks, since the database is what can't hold the rows. `ErrNotImplemented` is for what ant has yet to write.

On SQLite only a lock on the outermost query is left out in a transaction that holds the write lock. One inside `From`, `FromCTE` or `InSub` is still `ErrUnsupported` there, as before.

What raw SQL reads is unknown. `FromRaw` is treated as a derived table, so PostgreSQL still locks what it can there.

## Rejected

- Refusing every lock that isn't on the outermost query of a plain table. It takes away locks that work, such as `SkipLocked` in a subquery.
- Moving the lock into the CTE or the derived table. In a recursive one PostgreSQL and MariaDB refuse it, and with a condition or a limit outside it would lock rows the query doesn't return.
