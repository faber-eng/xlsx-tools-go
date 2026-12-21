# Template fuzz gate

**Date:** 2026-12-20 · **Version:** 0.18.1

**Context:** A template part that was not well formed opened and filled, and the output did not read. The fuzz run found it. The run did not stop on that class of input, because it checked only the zip and the rows.

**Decision:**
- Run the three template targets with `-fuzzminimizetime=0`: `FuzzTemplateOpen`, `FuzzTemplateSheetXML` and `FuzzTemplateParts`. Set `TEMPLATE_FUZZ_DUMP` to a new empty folder and `TEMPLATE_FUZZ_OUTCOME_FILE` to a new file for each run.
- The gate fails when one of these is true:
  - The exit code is not zero.
  - The output has a line `Failing input written`.
  - The outcome tally has the key `""`.
  - The dump folder has a new file.
- Each run reports the number of worker process IDs (`pid`) in the tally. A run with fewer workers than expected does not count.
- Each fill output goes through `strictOutputProblem` (`encoding/xml` with `Strict` on) beside the read-back check. The check covers each XML part that the output changed. It needs one root, no text outside the root, and no attribute twice.
- Since 0.18.2, the strict scan refuses a bad reference, a `<` in an attribute value and a bad XML declaration. `strictRulesProblem` checks these in the output. The harness does not use `scrubCharacters` now. See `2026-12-22-strict-template-xml.md`.
- The gate found on 2026-12-21 that the open accepted bytes that are not UTF-8 and characters that XML does not allow. The fill copied them. The strict scan now refuses both (`xmlchars.go`). The harness does not scrub these bytes and characters any more, and `strictOutputProblem` checks each output part for them.
- `TestTemplateSavedFuzzFailures` reads the packages in `testdata/template-fuzz`. A name that starts with `badxml-` must give `CodeBadXML` at open.
- In the 0.18.0 gate run, `FuzzTemplateOpen` got only about 0.02% of its inputs past the zip layer. That is 1,618 of at least 9,371,500 inputs.
- A mutator that knows the structure of a template is an item for 1.0. It must keep the zip valid and change the XML inside the parts. The same item covers `FuzzXlsxWorkbook`.
- Since 0.18.2, the gate also runs the reader targets `FuzzXlsxWorkbook`, `FuzzTextWorkbook`, `FuzzXLS`, `FuzzCSVToXlsx` and `FuzzLegacyDecoders`. `FuzzXlsxWorkbook` changes bytes, as `FuzzTemplateOpen` does. The zip CRC check stops most of its inputs. Thus it tests the read of the rest of a damaged entry and the error paths more than the sheet XML. A reader target fails also when its last `execs` count is 0 or is not in the log. `gate.txt` shows the `execs` count and the `new interesting` count of each reader target.
- Keep the fuzz corpus of the bench box between runs.
- In the 0.18.1 gate run of 2026-12-21, `FuzzTemplateOpen` got 35.0% of its inputs past the zip layer: 1,578,479 of at least 4,511,000. The run started with the corpus of the earlier runs. The other cause of the change is not known.
- The smoke run of 2026-12-21 found the attribute `r:id:` (two colons are not a name). The strict scanner now needs at most one colon, not at an end, and a name-start character after the colon. It also needs a binding for each prefix (`xml` always has one). `strictOutputProblem` checks both.
