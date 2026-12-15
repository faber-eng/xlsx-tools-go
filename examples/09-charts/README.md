# 09: Charts

This example exports the sales by branch and adds three charts. A column chart is on the data sheet. A line chart and a pie chart are on a summary sheet.

```sh
go run ./examples/09-charts
```

Output: `examples/output/09-charts.xlsx`

## What it shows

- **A chart on the data sheet.** `AddChart("G2", xlsx.Chart{...})` puts a chart with a fixed size on the open sheet. The chart reads the cells, so the rows use no more memory.
- **A column or a key.** `Values: "B"` uses all data rows of column B. `Key: "q1"` uses the column of that `WriteObjects` key. `Values: "B2:B5"` is an explicit range.
- **A summary sheet.** Write the data sheet first. Then call `AddSheet("Summary", xlsx.AtPosition(0))` and put the charts on it with `DataSheet: "Sales"`. The data sheet must be complete or open. So the summary sheet comes second in the code and first in the tabs.
- **Series names.** The name of a series is its header cell, unless you set `Name`.

## Limits

The file has no cached chart values. Excel, LibreOffice and Google Sheets read the cells and show the chart. macOS Quick Look and Numbers show an empty chart.

Previous: [08-images](../08-images/README.md). Back to [all examples](../README.md)
