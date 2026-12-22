---
id: 270
title: "Relation reads filter the join model"
area: relations
status: active
tags: [ManyToMany, HasManyThrough, HasOneThrough, Include, Has, soft-delete, Filter]
issues: [633]
related: [40, 44, 64, 182, 243]
changed_by: []
code: [model_config.go, model_schema.go, query_builder.go, query_cond.go, relation_include.go, relation_pivot.go]
tests: [tests/conformance/relations/many_to_many_model_test.go]
---

# 270. Relation reads filter the join model

**In short:** A link counts only if it passes the join model's global filters, including soft delete.

## Decision

Apply the join model's filters in typed relation loads, joins, predicates, and aggregates. A limited Include filters join rows before numbering each parent's rows. Filters use the statement's context. Ignoring filters on the owner or target does not switch off the intermediate model's filters.

A through relation uses the model named by its middle field, even without a `Table` field for that model in the context. A string-named pivot resolves against the context's models by schema, table, and both key columns. With more than one match and any filters, Ant returns `ErrBadSchema` rather than choosing which filters to apply: at open time for known relations, or when a query uses a relation introduced later. A model-less pivot has no filters.

Apply the filters before aliasing the join source, so an `Exists`, `InSub`, or scalar subquery in a filter can still refer to the join row by its qualified name.

Explicit link writes keep their existing semantics. Restoring or replacing a deleted link is a separate decision.
