# No comments in the Go code

**Date:** 2026-12-06 · **Milestone:** 0.1.0

**Decision:** The Go code has no comments, also no doc comments. The README documents the public API. The names and the tests document the code.

**Why:** This follows the Faber Go principles. The TypeScript code has JSDoc, but the port does not copy it. The reasons from the TypeScript comments are in this memory folder.

**Impact:** Do not add a comment. If a reader needs the reason for a line, write a memory entry. pkg.go.dev shows the API without text. The README has the full description.
