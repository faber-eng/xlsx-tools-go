# Conditional formats

Date: 2026-12-25. Port of the npm package. Cell value rules, color scales and data bars.

## Decisions

- **The writer checks and copies the rules one time** (`formatPlan`), before the first byte of a sheet. The sheets of an overflow share the plan. So they count one time against the limit of the workbook.
- **The elements come after the data.** So a range such as `C2:C` can end at the last row. Only an open range can be left out.
- **The priority is the place in the list**, also when a rule before it is left out.
- **Formulas and the `val` of a point use the Excel escape.** Excel reads `_x0041_` there as `A`.
- **A color that is not hex is an error.** A cell style makes it black.
- **A percentile has 0 to 100.** Excel opens a file with 150, and then paints no cell.
- **Templates have no option.** The rules of a template move and grow with the area.

## Differences from the npm package

- The rules are constructors, not objects with `type`. A color scale takes 2 or 3 points in order, so a scale with one point gives "a color scale has 2 or 3 points".
- `ConditionalStyle` is its own type, because `Style` has no italic and no strike.
- An empty color text means that the field is not set.
- `Convert` takes the rules.

## What Excel does

- It opens a formula of 8,192 characters in a rule and refuses 8,193. It refuses a text value of 256 characters.
- A relative reference in a rule counts from the top left corner of the box around all its ranges.
- It joins two rules that have the same condition and the same style, when their cells touch.
