---
id: 268
title: "Relations refuse plain integer-to-text keys"
area: relations
status: active
tags: [Open, ErrBadSchema, foreign-key, Morph, Include]
issues: []
related: [125]
changed_by: []
code: [internal/meta/meta.go]
tests: [tests/features/relations/configuration_test.go]
---

# 268. Relations refuse plain integer-to-text keys

**In short:** A relation that pairs a plain integer key with a plain text key returns `ErrBadSchema`.

## Decision

When ant resolves a direct relation, it refuses a plain integer key matched to a plain text key. SQLite may compare the two in SQL but return child keys that do not match the parent keys in memory. PostgreSQL may reject the bind altogether. The error names both fields and the relation. It is reported while opening a context, including for polymorphic relations.

Pointer nullability, named scalar types, and integer width or signedness on their own do not make keys incompatible. Custom `driver.Valuer` types remain responsible for their stored representation. Pivot relations do not compare the two endpoint keys to each other. Use compatible fields or an explicit typed query for a legacy schema that stores the same ID in two representations.
