# Shorter text cells and the speed pass

Date: 2026-12-27. Version: 0.27.0.

## Decisions

- A text cell has `xml:space="preserve"` only when its text has white space at its first or last character. The npm package 0.37.0 has the same rule and the same list of characters.
- The check comes after the cut to 32,767 units and after the escape, because both can change the last character.
- Rich text, comments and the constant texts of a template keep the attribute in each case.
- The tests with old hashes put the attribute back (`withOldSpaceAttributes`), so the old hashes still prove that nothing else changed.
- `csvFieldWriter.writeRow` keeps the pending bytes in a local variable for one row. It stores them in the output before each flush and takes them from there after it, because `flush` and `Abort` use them.

## Ideas that we closed

- One `os.Stat` less in `findTarget`. The gain is too small to measure, and a second way through this code needs tests on three systems. The temporary file and the rename are the price for the old file that stays after a failed export.
- Sometimes a CSV export needs about 5 MB more for a moment. On one CPU, one garbage collection then ends late. The next collection frees this memory. It is not a leak. 0.26.1 has it more often than the versions before it. The reason is not known.
