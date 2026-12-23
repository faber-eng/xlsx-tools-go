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

**The 0.18.3 gate run (2026-12-22, commit b6e0be4): FAIL, explained, rerun passed**
- This was the first full run with 4 targets at the same time, 30 minutes for each target. Six targets passed. `FuzzXlsxWorkbook` and `FuzzXLS` each had one input above the wall time limit of 5 seconds (`fuzzTimeLimit`). There was no panic and no wrong output.
- `FuzzXlsxWorkbook`, 5.16 s: the input has 2 MB of sheet XML in 3,432 bytes, and the test reads it 5 times. It is slow only with the fuzz instrumentation: approximately 1.8 s, and 3.2 s at most in our runs. A normal build used 0.22 s at most. Thus 5 s of wall time has little margin for it.
- `FuzzXLS`, 5.13 s: **cause not proved**. The same input used 0.3 s to 1.2 s with the instrumentation in all later runs. The two failures were 30 minutes apart, so one event on the bench box does not explain both.
- The times of the two inputs are the same in 0.18.2 and 0.18.3 (40 runs each). The convert time of the `.xls` input is linear in the output text.
- The rerun of both targets for 30 minutes passed, with the two inputs in the corpus. No run was above 3 seconds.
- Since 2026-12-23, the reader targets have a limit of 5 s of CPU time and a limit of 10 s of wall time. CPU time does not show a wait or a deadlock, so the wall limit stays. The repeat rule and the log are the same as for the templates. The limits are in `reader_fuzz_time_test.go`, and the two inputs are in `testdata/fuzz`.

**The 0.19.0 gate run (2026-12-23, commit 261e313): FAIL, accepted with an explanation**
- Seven of eight targets passed. `FuzzTemplateOpen` had one 5 KB input with 2.24 s of CPU time. The same input uses 10 ms in a normal build.
- A second run of 30 minutes logged nine more inputs with a first run of 0.34 s to 1.2 s. No input was slow in each repeat. One input of 86 bytes used 350 ms, and then 19 µs. The CPU time is the time of the whole process, so it includes work that does not come from the input. The cause of the 2.24 s is not known.

**The CPU limit since then**
- When the first run of an input uses 2 s or more, the test runs the input again, 3 times at most. It stops at the first run below 2 s. The test fails only when each run is slow. A wrong result in a repeat also fails the test.
- `TEMPLATE_FUZZ_SLOW_FILE` names a log. It gets one line for each slow first run, with the SHA-256 and all times. The inputs go to the folder with the same name and `.inputs`. They do not go to `TEMPLATE_FUZZ_DUMP`, because a new file there means a failure.
- Set `TEMPLATE_FUZZ_SLOW_FILE` in each gate run and report its lines. A slow first run is not a failure, but the unknown cause must stay visible.
- The reader targets do not have this rule. They still measure wall time.
