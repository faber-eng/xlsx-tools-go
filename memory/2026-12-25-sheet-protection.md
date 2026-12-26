# Sheet protection

Date: 2026-12-25. Port of the npm package. `Options.Protection` and `WithProtection` protect a sheet, with or without a password.

## Decisions

- **The hash has the round number after the hash.** The key of a file password has it before. A test computes it from the specification.
- **The writer keeps the last hash only.** Sheets that follow each other with one password cost one derivation.
- **A sheet without protection has no new check for each cell.** `openSheet.styledColumns` replaces the length of `columnOverrides` in `appendCell`. A protected sheet sets it to 16,384, so each of its cells takes the style path of protected sheets.
- **`Lock` is not in the text of a style.** A protected sheet makes the unlocked style from the number of the normal style.
- **`data-locked` is read only for a protected sheet.** So a sheet without protection does not get more style values.
- **Templates have no option.** The template owns its protection.

## Differences from the npm package

- An empty `Password` means no password. npm makes an error for `''`.
- `Convert` takes `Protection`. The `convert` functions of npm do not.
- The option is a struct with `Allow` fields and two `Deny` fields, so that the zero value is the default of Excel.

## What Excel does

- It sorts a protected range only when all its cells are unlocked.
- Its object model refuses `AutoFilter` on each protected sheet. So a script cannot test the filter buttons.
- `selectUnlockedCells="1"` alone gives no selection at all.
- A merged cell with one locked column takes a new value, but Excel does not clear it.
