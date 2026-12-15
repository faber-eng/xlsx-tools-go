# The readers give formulas, and the writer writes them again

**Date:** 2026-12-16 · **Version:** 0.12.0

**Decision:** `ReadOptions.Formulas` makes `Rows`, `Objects`, `ReadRows` and `ReadObjects` give a `ValueFormula` value for each formula cell of an `.xlsx` or SpreadsheetML sheet. The port copies step 6b of the npm package 0.22.1, with the fixes of its security review from the start. Without the option, the output and the speed do not change.

**API:**
- `Value` has the kind `ValueFormula` and the method `AsFormula() (FormulaValue, bool)`. The `Value` struct keeps its size of 64 bytes: the new field is one pointer, and `flag` now sits next to `kind`.
- `FormulaValue` has the exported fields `Formula`, `Result` and `Array`. The builders are `Formula(text)`, `WithResult`, `WithArray` and `Value()`. `Value()` makes a nested result flat, so a result is never a formula value.
- `Cell.Value` and the values of `WriteObjects` accept a formula value. A `FormulaValue` in an object map still works. `Cell.Formula` and a formula value on one cell is an error, as in npm.
- The option is a field of `ReadOptions`, as the other read options are. The conversions and the command copy `ReadOptions`, so each conversion calls `withoutFormulas()` before it reads. The conversions never read formulas.

**Same as npm:**
- 8,192 characters for an `.xlsx` formula, also after the shift of a shared dependant. 32,768 for SpreadsheetML (R1C1 text). The unit is the UTF-16 code unit. A check of the byte length comes first, so the common case costs nothing.
- 65,536 shared masters for each sheet, 32 MiB of shared data. A master counts 320 bytes and 24 bytes for each reference. It also counts the larger of two sizes: the UTF-8 length of the text, or 2 bytes for each UTF-16 unit. The eviction lists compact at 131,072 entries.
- The array rules (formula in the top left cell, 1,048,576 cells at most, no overlap, no formula inside a range) are in `arrayareas.go`. The writer, the `.xlsx` reader and the SpreadsheetML reader use them. A segment tree over the 16,384 columns holds the state (two `[]int32` of 32,768 numbers, 256 KiB). See the review fixes. The writer gives a plain error. The readers give `CodeBadValue`.
- `</f>` does not end the text capture of an enclosing `<v>` or `<t>`. `wantText` is `inValue || inInlineText || inFormula` after each close. This also applies without the option.
- The R1C1 output has 8 times the input at most. The converter builds the output in one byte slice and makes one string.
- The writer writes `t="array" ref=...` for `Array`, `t="e"` for a formula value whose result is an error text, and `t="str"` for a text result (never a number, also with `DetectNumbers`). A plain `Cell.Formula` with a text result keeps `t="str"`, as before.
- 90 new read files and 16 new writer cases compare with npm 0.22.1 (`TestFormulaConformance`, `TestConformance`). All older fixtures did not change after the regeneration with 0.22.1.

**Different from npm (and why):**
- No row queue. The Go reader gives each row to the loop at once, so the pause at 4,194,304 characters of text has no use. The memory of a row has the limit of 64 MiB of text bytes. A shifted dependant counts its text for this limit (npm counts it too).
- The row limit is in bytes (64 MiB), as it was before. npm counts 32 Mi characters.
- Go strings are flat. The shifted text goes into one reusable `[]byte` and then into one exact string, so a long shifted text does not grow in pieces. The text of a master is a copy (`strings.Clone`), so it does not keep the parse buffer.
- The tokenizer works on UTF-8 bytes. All bytes of 0x80 and above count as name characters, as the UTF-16 units of 0x80 and above do in npm. The results are the same for all inputs, and `FuzzFormula` checks the invariants.
- The `Result` of a formula that has no saved value is an empty `Value`, not `null`.
- Messages of the writer start with `xlsx: ` and with a small letter, as the other writer messages do.

**Review fixes (security review of the Go port):**
- Wide array ranges: the old claim looped over each column of each range, so 1,048,576 rows of `A1:XFD1` took 20.9 s. The tree answers "highest end row over a column range" and assigns a range in O(log 16,384). The results equal the old rules (a random test compares them). Now 0.90 s with `Formulas` and 0.67 s without. npm 0.22.0 had the old loops (131,072 rows took 2.7 s on and 0.37 s off). npm 0.22.1 has the same fix.
- 32-bit: the shared index and the array cell count use `int64`. npm has no overflow (JavaScript numbers).
- R1C1 output: the conversion stops when the output has more than 98,304 bytes. The reader gives `CodeLimit` for output longer than 32,768 UTF-16 units. The limit is 32,768, not 8,192, because npm accepts a 32,767-character SpreadsheetML formula without a reference (`s-limit-32767`). npm 0.22.0 did not check its output: a 32,768-character input gave 262,143 characters. npm 0.22.1 has the same output limit, so Go and npm agree. The files `s-r1c1-growth-error` and `s-r1c1-growth-under` cover it.
- Without `Formulas`, the nested `<v>` and `<t>` text rule is the same as npm 0.22.0 (`ab<v>1</v>cd` in an inline string gives `abcd`). We keep it. Two conformance files cover it.
- Master budget: `max(len(text), 2 * UTF-16 units)`. A CJK master counts 3 bytes for each character, as Go stores it. npm counts 2 bytes for each unit. A LIMIT can fire earlier in Go for CJK text. No conformance file changed. The live heap with 65,536 masters of CJK text stops at 10.6 MB above the baseline.
- The writer does not escape `_xHHHH_` in formulas or in text. npm does not escape it either, so we keep this. npm also allows a merge over an array range, so Go allows it.
- `FuzzWriterFormulaRoundTrip` writes formula values and reads them again.

**Tests:**
- `formularefs_test.go` ports the tokenizer, shift and R1C1 tests. `formulas_read_test.go` ports the read tests of `.xlsx` and SpreadsheetML. `formulas_write_test.go` ports the write tests.
- `formulas_parity_test.go` compares the text of 100+ formulas in two Excel files with the text that Excel reports (`testdata/formulas/excel-formulas.json`).
- `formulas_safety_test.go` has the limit tests and the heap tests. A heap test checks the live heap after `runtime.GC()` and subtracts the baseline after the open. It never checks a peak sample. A peak sample counts garbage, and it differs between platforms (the npm lesson).
- `FuzzFormula`: 10 minutes, 1,660,694 inputs with 12 workers and no failure (508 interesting inputs). It checks these tokenizer rules. The references are in order and inside the text. A shift by zero returns the input. The R1C1 output has 8 times the input at most. Nothing panics. It also reads three kinds of input: `.xlsx` rows, shared and array formulas, and SpreadsheetML.
- `TestFormulaMutants` runs 4,000 mutants on each test run. It checks that a read with `Formulas` gives the same results as a read without it.

**Numbers (Windows 10, AMD Ryzen 5 4600H, Go 1.27):**
- `BenchmarkRead100k` (no formulas), 6 runs, median: 235.3 ms ns/op before the change, 230.9 ms ns/op after. The allocations are the same (301,766 for each op). The difference is inside the noise.
- `BenchmarkReadFormulasOff100k` and `BenchmarkReadFormulas100k` (100,000 rows, 5 columns, 4 formula cells for each row, the same file): 241 ms and 33 MB with the option off. 313 ms and 84 MB with the option on. The allocations go from 101,437 to 901,485 for each op.
- Heap with the option, measured as the live heap above the baseline after a collection. 200,000 rows with one group for each row, with a group in 4 columns and with array formulas: 0.0 MB. 65,536 live masters of 18 characters: 18.4 MB. 2,000 masters of 8,000 characters: 15.1 MB. 65,536 masters with 60 three-byte characters: 23.6 MB. The same masters with 200 characters stop with `CodeLimit` after 30.8 MB.
