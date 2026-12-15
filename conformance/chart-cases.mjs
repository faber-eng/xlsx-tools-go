const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const columns = [{ key: 'month', header: 'Month' }, { key: 'revenue', header: 'Revenue', format: '#,##0' }, { key: 'cost', header: 'Cost' }]

function monthObjects(count) {
    const objects = []
    for (let index = 0; index < count; index++) objects.push({ month: MONTHS[index % 12], revenue: 100 + index * 10, cost: 60 + index * 5 })
    return objects
}

const data = (count = 12) => ({ call: 'objects', objects: monthObjects(count), objectColumns: columns })
const chart = (options = {}) => ({ call: 'addChart', chart: { cell: 'F2', type: 'column', series: [{ values: 'B' }], ...options } })
const sheet = (name, options = {}) => ({ call: 'addSheet', name, ...options })
const rows = (...list) => ({ call: 'rows', rows: list })
const textRow = (...values) => ({ cells: values.map(value => ({ value })) })

export function chartCases() {
    const cases = []
    const add = (name, steps, options, extra = {}) => cases.push({ name: `chart-${name}`, ...(options ? { options } : {}), steps, ...extra })
    const refuse = (name, steps, code, options) => add(name, steps, options, { error: 'ChartError', code })

    add('column-clustered', [data(), chart({ type: 'column', categories: 'A', series: [{ values: 'B' }, { values: 'C' }], title: 'Revenue and cost', xAxisTitle: 'Month', yAxisTitle: 'Amount' })])
    add('column-stacked', [data(), chart({ type: 'column', grouping: 'stacked', categories: 'A', series: [{ values: 'B' }, { values: 'C' }], legend: 'bottom' })])
    add('column-value-labels', [data(), chart({ type: 'column', dataLabels: 'value', numberFormat: '#,##0', series: [{ values: 'B' }] })])
    add('bar-clustered', [data(), chart({ type: 'bar', categories: 'A', dataLabels: true, series: [{ values: 'B', color: '#FF0000' }], legend: 'none' })])
    add('bar-stacked', [data(), chart({ type: 'bar', grouping: 'stacked', categories: 'A', series: [{ values: 'B' }, { values: 'C' }], gridlines: false })])
    add('line-markers', [data(), chart({ type: 'line', categories: 'A', series: [{ values: 'B', name: 'Sales' }, { values: 'C' }], title: 'Trend', legend: 'top' })])
    add('line-no-markers', [data(), chart({ type: 'line', markers: false, categories: 'A', series: [{ values: 'B' }], dataLabels: 'value', legend: 'left' })])
    add('pie-percent', [data(), chart({ type: 'pie', categories: 'A', series: [{ values: 'B' }], dataLabels: 'percent', numberFormat: '0.0%', title: 'Share', legend: 'bottom' })])
    add('pie-plain', [data(5), chart({ type: 'pie', series: [{ values: 'C' }] })])
    add('pie-key-categories', [data(), chart({ type: 'pie', categoriesKey: 'month', series: [{ key: 'revenue' }], dataLabels: true })])
    add('text-escaping', [data(3), chart({
        type: 'column', title: 'Sales & <costs> "2026"', xAxisTitle: "It's <x>", yAxisTitle: 'A\u0001B\u001FC', numberFormat: '#,##0 "units" & more',
        series: [{ values: 'B', name: 'N<1> & \u0008M' }],
    })])
    add('colors', [data(), chart({
        type: 'column',
        series: [{ values: 'B', color: '#ff0000' }, { values: 'C', color: '00ff00' }, { values: 'B' }, { values: 'B' }, { values: 'B' }, { values: 'B' }, { values: 'B' }, { values: 'C', color: '#AbCdEf' }],
    })])
    add('palette-repeat', [data(), chart({ type: 'line', series: Array.from({ length: 8 }, (_, index) => ({ values: index % 2 === 0 ? 'B' : 'C' })) })])
    add('series-by-key', [data(), chart({ type: 'column', categoriesKey: 'month', series: [{ key: 'revenue' }, { key: 'cost', name: 'Costs' }] })])
    add('series-explicit-ranges', [data(), chart({
        type: 'column', categories: '$A$2:$A$5',
        series: [{ key: 'cost' }, { values: 'B2:B5' }, { values: 'B3:E3' }, { values: 'D9:D2' }, { values: 'C4' }, { values: '$B$2:$B$13' }, { values: '$C' }],
    })])
    add('header-rows-two-levels', [
        { call: 'header', html: '<tr><th rowspan="2">Name</th><th colspan="2">Group</th></tr><tr><th>Total</th><th>Share</th></tr>' },
        rows(textRow('a', 1, 2), textRow('b', 3, 4), textRow('c', 5, 6)),
        chart({ type: 'column', cell: 'F1', categories: 'A', series: [{ values: 'B' }, { values: 'C' }] }),
    ])
    add('no-header-rows', [rows(textRow('a', 1), textRow('b', 2)), chart({ type: 'column', cell: 'D1', series: [{ values: 'B' }] })])
    add('header-only-sheet', [{ call: 'header', html: '<tr><th>A</th><th>B</th></tr>' }, chart({ type: 'column', cell: 'D1', categories: 'A', series: [{ values: 'B' }] })])
    add('empty-sheet', [chart({ type: 'line', cell: 'D1', series: [{ values: 'B' }, { values: 'C' }] })])
    add('dashboard-position-zero', [
        data(5),
        sheet('Summary', { position: 0 }),
        rows(textRow('Dashboard')),
        chart({ type: 'bar', cell: 'C2', dataSheet: 'sheet1', categories: 'A', series: [{ key: 'revenue' }] }),
        chart({ type: 'line', cell: 'C20', dataSheet: 'SHEET1', series: [{ values: 'C' }] }),
    ])
    add('dashboard-hostile-names', [
        { call: 'objects', objects: monthObjects(4), objectColumns: columns },
        sheet(`It's <a> & "b"`),
        rows(textRow('x', 1)),
        sheet('Summary', { position: 0 }),
        chart({ type: 'column', cell: 'B2', dataSheet: `it's <a> & "b"`, series: [{ values: 'B' }] }),
        chart({ type: 'column', cell: 'B20', dataSheet: 'Sheet1', categories: 'A', series: [{ key: 'revenue' }] }),
    ])
    add('numbering-across-sheets', [
        data(3),
        chart({ type: 'column', cell: 'F1' }),
        sheet('Second', { position: 0 }),
        data(4),
        chart({ type: 'line', cell: 'F1' }),
        chart({ type: 'pie', cell: 'F20', series: [{ values: 'C' }] }),
        sheet('Third'),
        data(2),
        chart({ type: 'bar', cell: 'F1', dataSheet: 'Sheet1' }),
    ])
    add('images-and-charts', [
        data(3),
        { call: 'addImage', fixture: 'square-16x16.png', cell: 'F1' },
        chart({ type: 'column', cell: 'F5' }),
        { call: 'addImage', fixture: 'other-16x16.png', cell: 'F25' },
        { call: 'addImage', fixture: 'square-16x16.png', cell: 'H25' },
        chart({ type: 'pie', cell: 'F30', series: [{ values: 'C' }] }),
    ])
    add('cell-images-and-charts', [
        { call: 'header', html: '<tr><th>Name</th><th>Picture</th></tr>' },
        rows({ cells: [{ value: 'one' }, { value: '', image: { fixture: 'red-60x40.png', alt: 'red' } }] }, { cells: [{ value: 'two' }, { value: '', image: { fixture: 'square-16x16.png' } }] }),
        chart({ type: 'bar', cell: 'D2', categories: 'A', series: [{ values: 'A' }] }),
        { call: 'addImage', fixture: 'other-16x16.png', cell: 'D30', alt: 'logo' },
    ], { columnWidths: [12, 20] })
    add('anchor-size-offset', [data(), chart({ type: 'column', cell: 'AB10', width: 640, height: 360, offsetX: 5, offsetY: 6 })])
    add('anchor-edge', [data(), chart({ type: 'column', cell: 'XFD1048576', width: 65535, height: 65535, offsetX: 65535, offsetY: 65535 })])
    add('anchor-offset-clamp', [data(), chart({ type: 'line', cell: 'B2', offsetX: 500, offsetY: 9000 })], { columnWidths: [10, 10, 10] })
    add('anchor-lowercase-cell', [data(), chart({ type: 'column', cell: 'c3', width: 1, height: 1 })])
    add('hostile-sheet-name', [data(3), chart({ type: 'column', categories: 'A', series: [{ values: 'B' }, { values: 'C' }] })], { sheetName: `A'B & <C> "D"` })
    add('same-key-two-calls', [
        sheet('Data'),
        { call: 'objects', objects: [{ a: 1, b: 2 }] },
        { call: 'objects', objects: [{ a: 3, b: 4 }], objectColumns: [{ key: 'a' }, { key: 'b' }] },
        sheet('Sum', { position: 0 }),
        chart({ type: 'column', cell: 'B2', dataSheet: 'DATA', series: [{ key: 'b' }] }),
    ])
    add('series-255', [data(), chart({ type: 'line', series: Array.from({ length: 255 }, (_, index) => ({ values: index % 2 === 0 ? 'B' : 'C' })) })])
    add('charts-64-on-a-sheet', [data(), ...Array.from({ length: 64 }, (_, index) => chart({ type: ['column', 'bar', 'line', 'pie'][index % 4], cell: `F${1 + index * 3}`, series: [{ values: 'B' }] }))])
    add('title-255', [data(3), chart({ type: 'column', title: 'x'.repeat(255), series: [{ values: 'B', name: 'y'.repeat(255) }] })])
    add('empty-text-options', [data(3), chart({ type: 'column', title: '', xAxisTitle: '', yAxisTitle: '', numberFormat: '', series: [{ values: 'B', name: '' }] })])
    add('rows-read-back-with-second-sheet', [data(40), chart({ type: 'column', categories: 'A', series: [{ values: 'B' }, { values: 'C' }] }), sheet('Two'), data(3)])

    refuse('error-bad-range-a0', [data(), chart({ series: [{ values: 'A0' }] })], 'BAD_RANGE')
    refuse('error-bad-range-2d', [data(), chart({ series: [{ values: 'B2:C9' }] })], 'BAD_RANGE')
    refuse('error-bad-range-sheet-name', [data(), chart({ series: [{ values: 'Sheet1!B2' }] })], 'BAD_RANGE')
    refuse('error-missing-key', [data(), chart({ series: [{ key: 'missing' }] })], 'BAD_RANGE')
    refuse('error-key-before-write', [chart({ series: [{ key: 'revenue' }] })], 'BAD_RANGE')
    refuse('error-ambiguous-key', [
        sheet('Data'),
        { call: 'objects', objects: [{ a: 1, b: 2 }] },
        { call: 'objects', objects: [{ b: 3 }], objectColumns: [{ key: 'b' }] },
        sheet('Sum', { position: 0 }),
        chart({ cell: 'B2', dataSheet: 'Data', series: [{ key: 'b' }] }),
    ], 'BAD_RANGE')
    const ambiguousColumn = key => refuse(`error-ambiguous-column-${key}`, [
        sheet('Data'),
        { call: 'objects', objects: [{ a: 1, b: 2, c: 3 }], objectColumns: [{ key: 'a' }, { key: 'b' }] },
        { call: 'objects', objects: [{ a: 1, b: 2, c: 3 }], objectColumns: [{ key: 'c' }, { key: 'b' }] },
        sheet('Sum', { position: 0 }),
        chart({ cell: 'B2', dataSheet: 'Data', series: [{ key }] }),
    ], 'BAD_RANGE')
    ambiguousColumn('a')
    ambiguousColumn('c')
    for (const testCase of cases) if (testCase.name.startsWith('chart-error-ambiguous-column-')) testCase.checkMessage = true
    refuse('error-unknown-data-sheet', [data(), chart({ dataSheet: 'Later' })], 'BAD_SHEET')
    refuse('error-too-many-series', [data(), chart({ series: Array.from({ length: 256 }, () => ({ values: 'B' })) })], 'TOO_MANY_SERIES')
    refuse('error-pie-two-series', [data(), chart({ type: 'pie', series: [{ values: 'B' }, { values: 'C' }] })], 'TOO_MANY_SERIES')
    refuse('error-too-many-charts-on-a-sheet', [data(), ...Array.from({ length: 65 }, () => chart({ type: 'column' }))], 'TOO_MANY_CHARTS')
    refuse('error-bad-type', [data(), chart({ type: 'donut' })], 'BAD_OPTION')
    refuse('error-title-256', [data(), chart({ title: 'x'.repeat(256) })], 'BAD_OPTION')
    refuse('error-bad-color', [data(), chart({ series: [{ values: 'B', color: 'red' }] })], 'BAD_OPTION')
    refuse('error-pie-color', [data(), chart({ type: 'pie', series: [{ values: 'B', color: '#FF0000' }] })], 'BAD_OPTION')
    refuse('error-percent-labels-on-column', [data(), chart({ dataLabels: 'percent' })], 'BAD_OPTION')
    refuse('error-stacked-line', [data(), chart({ type: 'line', grouping: 'stacked' })], 'BAD_OPTION')
    refuse('error-bad-cell', [data(), chart({ cell: 'XFE1' })], 'BAD_OPTION')
    refuse('error-width-65536', [data(), chart({ width: 65536 })], 'BAD_OPTION')
    refuse('error-negative-offset', [data(), chart({ offsetX: -1 })], 'BAD_OPTION')
    return cases
}
