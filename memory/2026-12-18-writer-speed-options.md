# Compression option and WriteValues

**Date:** 2026-12-18 · **Version:** 0.16.0

**Context:** Most of the CPU time of a large export is deflate. Rows with new `[]Cell` slices cost more CPU time than the rest of the writer. The user approved two additive features.

**Decisions:**
- `Options.Compression` is a small type with two values, `CompressionDefault` (zero) and `CompressionFast`. A raw level would fix the level numbers of `compress/flate` in the API. It would also allow levels that give no gain, and it would need a range check. Two names keep the API small. The level behind `CompressionFast` can change in a later version. `CompressionDefault` must never change its bytes.
- `CompressionFast` is `flate.BestSpeed`, the level that the picture and drawing entries already use. Level 3 gives a smaller file than level 1, but it costs more CPU time. Level 1 gives most of the gain, and it needs no new cache.
- The zero value keeps the bytes of 0.15.0. Without pictures, the sheets use the default compressor of `archive/zip`. With pictures, the first picture registers `workbook.compress`, and later entries use level 5. Changing `zipDefaultLevel` alone would change no file without pictures, and it would change files with pictures. So `CompressionFast` only sends every entry to the existing fast cache (`createEntry`). `TestDefaultCompressionKeepsTheBytesOfVersion0150` pins three hashes from 0.15.0.
- A bad value is an error in `resolveOptions`. The conversions check it first and return `ConvertBadOption`, because they create the writer at the first row.
- `WriteValues(rows [][]Value) error` copies each value into a reused `[]Cell` of the writer and calls the normal layout. It sets only the `Value` field, and it sets the field to `Value{}` after each row. Nothing in the layout changes a `Cell`, so the other fields stay zero.
- A profile showed that a direct path that skips `Cell` does not pay. We rejected it. In the profile of `WriteValues` with reused slices, `addValueRow` itself was a very small part of the CPU time. The rest is the layout, the XML and deflate. A direct path could save only the copy of 64 bytes for each cell. It would copy the cell rules (types, formulas, column formats), and a copy of rules can drift. The gain of `WriteValues` comes from the caller: no 344-byte `Cell` and no `Row` for each cell.
- `rowHeight` uses the built-in `max` and `min`. `math.Max` was a call that the compiler did not inline, and it showed in the profile. The output is the same for finite numbers. `placeCell` stays as it is.
- `WriteValues` has no header form. A header cell needs a type or a format, and then it is a `Cell`. `WriteHeaderRows` stays.

**Impact:**
- Do not add a field to `Cell` that the layout changes in `placeCell`. `addValueRow` relies on the other fields staying zero.
- Do not keep a reference to the `[]Value` of the caller. A test overwrites the slices after each call and compares the file.
- The numbers of the laptop run are in the report of the work, not in the documents.
