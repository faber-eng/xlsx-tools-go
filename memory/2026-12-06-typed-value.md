# Typed cell values

**Date:** 2026-12-06 · **Milestone:** 0.1.0

**Decision:** `Cell.Value` has the type `Value`. The functions `Text`, `Number`, `Int`, `Bool`, `Date` and `Empty` make a `Value`. The field is not `any`.

**Why:** The Faber principles do not allow `any`. A closed type also removes a type switch on each cell, and the compiler finds a wrong value.

**Impact:** To add a value type, add a `valueKind`, a constructor, and a case in `toGridCell`.
