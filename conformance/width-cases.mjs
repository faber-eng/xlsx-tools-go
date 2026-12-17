const cell = (value, style, extra) => ({ value, ...(style ? { style } : {}), ...(extra ?? {}) })
const row = (...cells) => ({ cells })
const rows = (...list) => ({ call: 'rows', rows: list })
const header = (...list) => ({ call: 'header', rows: list })
const texts = (...values) => row(...values.map(value => cell(value)))
const html = text => ({ call: 'convert', html: text })
const sheet = (name, options = {}) => ({ call: 'addSheet', name, ...options })

const NUMERIC_FORMATS = [
    'General', '0', '0.00', '#,##0', '#,##0.00', '0.0%', '0%', '0.00E+00', '0E+0', '#,##0.00;[Red]-#,##0.00',
    '#,##0;(#,##0);"zero"', '"$"#,##0.00', '[$EUR] 0.00', '0.00,"K"', '0,', '0,,"M"', '#,##0.0,,', '00000', '#', '#.#', '?/?',
    '0 "units"', '\\$0.00', '_(* #,##0_)', '0.00_);(0.00)', 'General" kg"', '"Total: "0.00', '0;;;', ';;;', '0.000000000000',
]
const DATE_FORMATS = [
    'yyyy-mm-dd', 'yyyy-mm-dd hh:mm:ss', 'dd/mm/yy', 'm/d', 'mmmm d, yyyy', 'mmm', 'mmmmm', 'dddd', 'ddd mmm d', 'yy', 'yyy', 'ss',
    'h:mm AM/PM', 'h:mm A/P', '[h]:mm:ss', '[mm]:ss', '[ss]', 'hh:mm:ss.000', 'hh:mm:ss.0', '[$-409]d mmmm yyyy', 'd "of" mmmm', 'YYYY-MM-DD',
]
const LITERAL_FORMATS = [
    '@', '"Total: "@', '@" units"', '[$¥-411] #,##0', '[$€] #,##0.00', '"日本語" 0', '"😀"0', '0\\', '0_', '0*', '\\', '_', '*', '[$', '[', '"', '0;', ';0', '0;-0;0;@',
    '[Red]0.00', '[Color10]0', '[>100]0;0.0', '0.0?', '#,##0.00_-', '0.00%;-0.00%', '0.0E-00', 'e+', 'GENERAL', 'General;General', '0 General 0',
]
const NUMBERS = [0, 1, -1, 7, 42.5, 1234567.5, -1234567.5, 0.5, 0.05, 0.005, 99.5, 999.5, 0.999, 12345678901234567000, 1e21, 1e-7, -0.4, 45123.75, -45123.75, 1e300]
const DATES = [0, 1, 36526.5, 45123.75, 60, 59.9999, 2958465]

function formatRows(formats, values) {
    const result = []
    for (const value of values) result.push(row(...formats.map(format => cell(value, { numberFormat: format }))))
    return result
}

export function widthCases() {
    const cases = []
    const add = (name, steps, options) => cases.push({ name: `width-${name}`, ...(options ? { options } : {}), steps })
    const refuse = (name, steps, options) => cases.push({ name: `width-${name}`, ...(options ? { options } : {}), error: 'Error', steps })

    add('cjk', [rows(
        texts('日本語のテキスト', '中文', '한국어 텍스트', 'abc'),
        texts('ＡＢＣ１２３', 'ｱｲｳ half', 'mixed 日本 text', 'abcdefghijkl'),
        texts('あ'.repeat(30), '中'.repeat(10), '가'.repeat(4), 'x'),
        texts('　', 'éè', 'กข', 'あ゙'),
    )])
    add('cjk-header-and-html', [
        { call: 'header', html: '<tr><th>名前</th><th>部署名前のテスト</th><th>Status</th></tr>' },
        { call: 'chunk', html: '<tr><td>田中</td><td>開発部</td><td>OK</td></tr><tr><td>山田太郎子</td><td>営業</td><td>保留中</td></tr>' },
    ])
    add('emoji', [rows(
        texts('😀', '😀😀😀', '👍🏽', '❤️'),
        texts('🇯🇵', '👨‍👩‍👧‍👦', '⌚', '⚡'),
        texts('© ® ™', '☀', '🔥 fire', 'a😀b😀c😀d'),
        texts('😀'.repeat(20), '😀'.repeat(30), '🌍', '𝐀'),
    )])
    add('multi-line', [rows(
        texts('short\na much longer second line\nx', 'a\r\nbb\r\nccc', 'trailing\n', '\n\nonly breaks'),
        texts('日本語\nabc', 'one line only', 'x\n'.repeat(5), 'line one is the longest of the lot\nb'),
        texts('a'.repeat(60) + '\nb', '\r', '\r\n', 'a\rb'),
    )])
    add('number-formats-numeric', [rows(...formatRows(NUMERIC_FORMATS, NUMBERS))])
    add('number-formats-dates', [rows(...formatRows(DATE_FORMATS, DATES))])
    add('number-formats-literals', [rows(...formatRows(LITERAL_FORMATS, [0, 1, -1, 1234.5, 0.5, 45123.75, -45123.75]))])
    add('number-formats-text-cells-ignore-format', [rows(
        row(cell('abc', { numberFormat: '0.00000000000' }), cell('abc', { numberFormat: '@' }), cell(true, { numberFormat: '0.0000000' })),
    )])
    add('number-without-format', [rows(
        row(cell(1), cell(123456789012), cell(1234567.891234), cell(-0.000001234), cell(1e21), cell(1e-7), cell(0.1 + 0.2), cell(-123456789.123)),
    )])
    add('dates', [rows(
        row(cell({ date: '2026-12-17T00:00:00.000Z' }), cell({ date: '2026-12-17T13:45:10.000Z' }), cell({ date: '1900-01-01T00:00:00.000Z' })),
    )], { dateTimeZone: 'utc' })
    add('booleans', [rows(row(cell(true), cell(false), cell(true, { fontSize: 20 }), cell(false, { fontSize: 20 })))])
    add('font-sizes', [rows(
        row(cell('Heading', { fontSize: 24 }), cell('Heading', { fontSize: 18 }), cell('Heading', { fontSize: 14 }), cell('Heading', { fontSize: 11 }), cell('Heading', { fontSize: 8 })),
        row(cell('Half', { fontSize: 9.5 }), cell(1234567.5, { fontSize: 16, numberFormat: '#,##0.00' }), cell('日本語', { fontSize: 20 }), cell(12, { fontSize: 12 }), cell('Bold text', { fontWeight: 'bold' })),
        row(cell('x', { fontSize: 100 }), cell('x', { fontSize: 1 }), cell('plain'), cell('line\nbreak is long', { fontSize: 15 }), cell('', { fontSize: 40 })),
    )])
    add('colspan-title', [
        header(row({ value: 'Sales Report for the whole year 2026', colspan: 4 }), texts('A', 'B', 'C', 'D')),
        rows(texts('x', 'y', 'z', 'w')),
    ])
    add('colspan-only-row', [rows(
        row({ value: 'A very long title that spans three columns', colspan: 3 }),
    )])
    add('colspan-mixed', [rows(
        row({ value: 'wide cell over two columns', colspan: 2 }, cell('plain'), cell('wide again', null, { colspan: 3 })),
        row(cell('a'), cell('b'), cell('c'), cell('d'), cell('e'), cell('f')),
        row({ value: 'rowspan only counts', rowspan: 2 }, cell('b')),
        row(cell('c')),
        row({ value: 12345, colspan: 2, style: { numberFormat: '#,##0.00' } }, cell('z')),
        row({ value: 'colspan 1 counts', colspan: 1 }, cell('zz')),
    )])
    add('colspan-html', [
        { call: 'header', html: '<tr><th colspan="4">Quarterly numbers for the department</th></tr><tr><th>Name</th><th>Q1</th><th>Q2</th><th>Total for the year</th></tr>' },
        { call: 'chunk', html: '<tr><td>North</td><td>1</td><td>2</td><td>3</td></tr><tr><td colspan="2">Merged body cell text</td><td>5</td><td>6</td></tr>' },
    ])
    add('convert-styles-and-formats', [html(
        '<table><tr><th colspan="3">Report 日本語</th></tr>'
        + '<tr><th>Item</th><th data-type="number" data-format="#,##0.00">Amount</th><th data-type="date">Date</th></tr>'
        + '<tr><td style="font-size: 20px">Large text</td><td data-type="number" data-format="#,##0.00">1234567.5</td><td data-type="date">2026-12-17</td></tr>'
        + '<tr><td>multi<br>line text here</td><td data-type="number" data-format="0.00%">0.256</td><td data-type="datetime">2026-12-17 13:45:10</td></tr></table>'
    )])
    add('long-text-clamps', [rows(texts('x'.repeat(200), 'あ'.repeat(60), 'short'))])
    add('column-fixed-and-wrap', [rows(
        texts('word '.repeat(30), 'a', '日本語'.repeat(10)),
        texts('b', 'c'.repeat(80), 'd'),
    )], { columns: [{ wrap: true }, {}, { wrap: false }] })

    add('auto-width-true', [rows(texts('abcdefghijklmnop', 'x'))], { autoWidth: true })
    add('auto-width-false', [rows(texts('abcdefghijklmnopqrstuvwxyz', 'x'), texts('日本語', 'y'))], { autoWidth: false })
    add('auto-width-false-empty', [], { autoWidth: false })
    add('auto-width-false-header-and-chunk', [
        { call: 'header', html: '<tr><th>Name</th><th>Description of the item</th></tr>' },
        { call: 'chunk', html: '<tr><td>one</td><td>a long description that is long</td></tr>' },
    ], { autoWidth: false, freezeRows: 1, autoFilter: true })
    add('auto-width-false-with-fixed', [rows(texts('abcdefghijklmnop', 'x', 'long text for the third column'))], { autoWidth: false, columnWidths: [12, 30] })
    add('auto-width-false-with-columns', [rows(texts('abcdefghijklmnop words words words words words words', 'x'))], { autoWidth: false, columns: [{ wrap: true }, { width: 20 }] })
    add('auto-width-false-wrap-rows', [rows(texts('word '.repeat(30), 'b'))], { autoWidth: false, columns: [{ wrap: true }] })
    add('auto-width-true-with-fixed', [rows(texts('abcdefghijklmnopqrstuvwxyz', 'short', 'a long third column text that is long'))], { autoWidth: true, columnWidths: [12] })
    add('auto-width-true-with-fixed-columns', [rows(texts('abc', 'short text', 'third'))], { autoWidth: true, columns: [{}, { width: 30 }] })
    add('auto-width-true-fixed-past-calculated', [rows(texts('abc'))], { autoWidth: true, columnWidths: [12, 14, 16] })
    add('auto-width-default-with-fixed', [rows(texts('abcdefghijklmnopqrstuvwxyz', 'short', 'third'))], { columnWidths: [12] })
    add('auto-width-true-image-free-wrap', [rows(texts('word '.repeat(30), 'b'))], { autoWidth: true, columns: [{ wrap: true }] })

    add('max-column-width-20', [rows(texts('a'.repeat(40), 'b'.repeat(15), 'c'))], { maxColumnWidth: 20 })
    add('max-column-width-5', [rows(texts('a'.repeat(40), 'bb', 'c'))], { maxColumnWidth: 5 })
    add('max-column-width-1', [rows(texts('a'.repeat(40), 'bb', 'c'))], { maxColumnWidth: 1 })
    add('max-column-width-fraction', [rows(texts('a'.repeat(40), 'bb'))], { maxColumnWidth: 12.5 })
    add('max-column-width-fraction-below-10', [rows(texts('a'.repeat(40), 'bb'))], { maxColumnWidth: 7.25 })
    add('max-column-width-100', [rows(texts('a'.repeat(120), 'bb', 'あ'.repeat(60)))], { maxColumnWidth: 100 })
    add('max-column-width-255', [rows(texts('a'.repeat(300), 'bb'))], { maxColumnWidth: 255 })
    add('max-column-width-with-fixed', [rows(texts('a'.repeat(40), 'b'.repeat(40)))], { maxColumnWidth: 15, columnWidths: [30] })
    add('max-column-width-with-merge', [rows(texts('a'.repeat(40), 'b'.repeat(40), 'c'.repeat(40)))], { maxColumnWidth: 15, autoWidth: true, columnWidths: [30] })
    add('max-column-width-wrap-rows', [rows(texts('word '.repeat(30), 'b'))], { maxColumnWidth: 12, columns: [{ wrap: true }] })

    add('add-sheet-options', [
        rows(texts('a'.repeat(40), 'b')),
        sheet('Off', { autoWidth: false }),
        rows(texts('a'.repeat(40), 'b')),
        sheet('Narrow', { maxColumnWidth: 15 }),
        rows(texts('a'.repeat(40), 'b')),
        sheet('Merge', { autoWidth: true, columnWidths: [30], maxColumnWidth: 25 }),
        rows(texts('a'.repeat(40), 'b'.repeat(40))),
        sheet('Default'),
        rows(texts('a'.repeat(40), 'b')),
    ])
    add('add-sheet-inherits-first-sheet-options', [
        sheet('Named first', {}),
        rows(texts('a'.repeat(40), 'b')),
        sheet('Second', {}),
        rows(texts('a'.repeat(40), 'b')),
    ], { maxColumnWidth: 18, autoWidth: true, columnWidths: [20] })
    add('add-sheet-inherits-auto-width-false', [
        sheet('Named first', {}),
        rows(texts('a'.repeat(40), 'b')),
        sheet('Second', {}),
        rows(texts('a'.repeat(40), 'b')),
    ], { autoWidth: false })
    add('add-sheet-before-rows-overrides-first', [
        sheet('Renamed', { maxColumnWidth: 30 }),
        rows(texts('a'.repeat(40), 'b')),
    ], { maxColumnWidth: 18 })
    add('objects-widths', [{
        call: 'objects',
        objects: [{ name: '田中太郎', amount: 1234567.5, note: 'a\nlonger line here', ok: true }, { name: 'x', amount: 0.5, note: 'b', ok: false }],
        objectColumns: [{ key: 'name', header: 'Name' }, { key: 'amount', header: 'Amount', format: '#,##0.00' }, { key: 'note', header: 'Note' }, { key: 'ok', header: 'OK' }],
    }])

    refuse('max-column-width-too-large-error', [rows(texts('a'))], { maxColumnWidth: 256 })
    refuse('max-column-width-negative-error', [rows(texts('a'))], { maxColumnWidth: -1 })
    refuse('max-column-width-below-one-error', [rows(texts('a'))], { maxColumnWidth: 0.5 })
    refuse('add-sheet-max-column-width-error', [sheet('B', { maxColumnWidth: 256 })])
    refuse('number-format-too-long-error', [rows(row(cell(12345, { numberFormat: '[$' + 'x'.repeat(300) })))])
    return cases
}
