# 03: Grouped rows with rowspan

This example exports orders and their lines. One order has one or more lines. The order number, the customer and the date go in one merged cell for each order.

```sh
go run ./examples/03-grouped-rowspan
```

Output: `examples/output/03-grouped-rowspan.xlsx`

## How it works

1. The query sorts the lines by order. All lines of one order come one after the other.
2. The first line of an order writes the order cells with `rowspan` set to the number of lines.
3. The next lines of that order do not write the order cells. The merged cells above fill these columns.

```go
currentOrderID := 0
for _, line := range page {
    startsOrder := line.OrderID != currentOrderID
    currentOrderID = line.OrderID
    rows.WriteString(lineHTML(line, startsOrder))
}
```

Keep `currentOrderID` outside the page loop. An order can start on one page and continue on the next page.

## Rowspans across pages

This example uses pages of 5 rows, so some orders start on one page and end on the next page. The writer remembers each open rowspan between calls to `WriteChunk`. You can split the pages at any row. The output is the same for all page sizes. The tests check this.

## Rules

- You must know the number of lines before you write the first line. Get it from the query, for example with `COUNT(*) OVER (PARTITION BY order_id)`.
- A rowspan that goes past the last row stops at the last row.
- `rowspan="0"` or a value that is not a number counts as 1.

Previous: [02-multi-level-header](../02-multi-level-header/README.md). Next: [04-large-export](../04-large-export/README.md)
