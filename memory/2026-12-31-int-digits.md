# An `Int` past 2^53

An Excel number is a float64. It holds each integer only up to 2^53 (9,007,199,254,740,992). Until 0.28.2, `Int` changed the last digits of a larger integer without an error. A plain Go integer in `WriteObjects` was already text with all the digits.

- `Int` past 2^53, or below -2^53, is now a text value with all the digits. The npm package does the same for a `bigint`.
- There is one place for the rule: `exactInteger`. `Int` and the unsigned integers in `WriteObjects` use it.
- The value has the kind `ValueText` and an internal mark. The CSV writer reads the mark and adds no formula guard, so a negative integer gets no apostrophe.
- A conditional format gives an error for such a value, because a comparison with text has a different result.
- `Int` returns only a `Value`, so it cannot give an error. A number with other digits and no message is worse than a text cell.
- `Number(float64(id))` stays the way to get the nearest number.
- The mark makes the value different from `Text` with the same digits under `==`. The README tells users to compare the results of `AsText`.
