---
id: 307
title: "A tracked slice owns a new child"
area: tracking
status: active
tags: [Add, SaveChanges, relation-slice]
issues: [729]
related: [30, 292]
changed_by: []
code: [track_entry.go, track_unit.go, internal/track/track.go]
tests: [tests/conformance/change_tracking/save_changes_test.go]
---

# 307. A tracked slice owns a new child

**In short:** Appending a new child to a tracked parent's writable relation already schedules its insert. Calling `Add` on that element leaves the insert with the parent.

## Decision

`Add` checks for membership while the address still identifies the element, including in a new child's own slice. If the child is added first, adding its parent takes over the insert while the element is still at that address.

The application must keep the child in the tracked graph until the save. `Remove` cancels an independent insert, but a child still in the slice is still inserted. Taking the child out of the slice cancels that insert. A separate value with identical fields still gets its own insert.

Until the save, the tracker remembers the address and key passed to `Add` so a matching `Remove` cannot delete an existing row with that key. When tracking a parent takes over a pending insert, rolling back the transaction restores the independent insert.

An append can leave the original pointer in an old array. Deleting an earlier element can leave it pointing at a different child or a cleared slot. Before the database generates a key there is no identity to follow across either move. Matching by value would combine distinct children, and rejecting `Add` would break callers whose slices never moved.

A foreign key may still name the previous parent. Looking at that parent alone would leave an extra insert under the wrong owner. Likewise a slice that was empty at the last call can hold a child now, with no intervening call to ant.
