const ACTIONS = [
    'formatCells', 'formatColumns', 'formatRows', 'insertColumns', 'insertRows', 'insertHyperlinks', 'deleteColumns', 'deleteRows',
    'sort', 'autoFilter', 'pivotTables', 'editObjects', 'editScenarios',
]
const OPERATORS = ['lessThan', 'lessThanOrEqual', 'equal', 'notEqual', 'greaterThanOrEqual', 'greaterThan', 'between', 'notBetween']
const UNICODE_PASSWORD = 'Zq9 unique \u00e4 \u20ac \ud83d\udd11 sheet'
const RED = { backgroundColor: '#ff0000' }

const row = (...values) => ({ cells: values.map(value => ({ value })) })
const rows = (...list) => ({ call: 'rows', rows: list })
const chunk = html => ({ call: 'chunk', html })
const sheet = (name, layout = {}) => ({ call: 'addSheet', name, ...layout })
const cellRule = (value, extra = {}) => ({ type: 'cellValue', range: 'A1:A3', operator: 'equal', value, style: RED, ...extra })
const numbers = count => rows(...Array.from({ length: count }, (_, index) => row(index, index * 2)))

const SCALE = { type: 'colorScale', range: 'A1:A3', min: { color: '#f8696b' }, max: { color: '#63be7b' } }

const LOCKED_HTML = '<table><tr data-locked="false"><th>a</th><th data-locked="true">b</th><td data-locked=" FALSE ">c</td></tr>'
    + '<tr><td data-locked="false" style="color:red">d</td><td data-locked="no">e</td><td>f</td></tr>'
    + '<tr data-locked="false"><td colspan="2">g</td><td data-locked="true">h</td></tr></table>'

function protectionCases(add) {
    add('protect-true', { protection: true }, [rows(row(1, 'a'))])
    add('protect-empty-sheet', { protection: true }, [])
    add('protect-password', { protection: { password: 'edit' } }, [rows(row(1))])
    add('protect-unicode-password', { protection: { password: UNICODE_PASSWORD, allow: { sort: true, autoFilter: true, formatColumns: true } }, autoFilter: true },
        [{ call: 'header', rows: [row('a', 'b')] }, rows(row(1, 2))])
    add('protect-long-password', { protection: { password: 'x'.repeat(255) } }, [rows(row(1))])
    add('protect-each-action', {}, [
        ...ACTIONS.flatMap(action => [sheet(action, { protection: { allow: { [action]: true } } }), rows(row(action))]),
        sheet('denyLocked', { protection: { allow: { selectLockedCells: false } } }),
        sheet('denyUnlocked', { protection: { allow: { selectUnlockedCells: false } } }),
        sheet('all', { protection: { allow: Object.fromEntries([...ACTIONS.map(action => [action, true]), ['selectLockedCells', false], ['selectUnlockedCells', false]]) } }),
        sheet('none', { protection: { allow: {} } }),
    ])
    add('protect-password-changes', {}, ['one', 'one', undefined, 'one', 'two', 'one'].flatMap((password, index) => [
        sheet(`s${index + 1}`, { protection: password === undefined ? true : { password } }), rows(row(index)),
    ]))
    add('protect-first-sheet-option', { protection: { password: 'edit' } }, [sheet('named'), rows(row(1)), sheet('plain'), rows(row(2))])
    add('protect-first-sheet-off', { protection: true }, [sheet('named', { protection: false }), chunk(LOCKED_HTML)])
    add('unlocked-cell-styles', { protection: true, dateTimeZone: 'utc' }, [
        rows({ cells: [{ value: 1 }, { value: 2, style: { locked: false } }, { value: 3, style: { locked: true } }, { value: null, style: { locked: false } }] }),
        rows({ cells: [{ value: 'link', link: 'https://example.com', style: { locked: false } }, { value: { date: '2026-01-01T00:00:00Z' }, style: { locked: false } }] }),
        rows({ cells: [{ value: 'f', formula: 'A1+1', style: { locked: false } }, { value: 'x', list: ['x', 'y'], style: { locked: false } }] }),
    ])
    add('unlocked-columns', {
        protection: true, dateTimeZone: 'utc',
        columns: [null, { locked: false }, { locked: false, width: 20, wrap: false, verticalAlign: 'top' }, { locked: true }],
    }, [
        { call: 'header', rows: [row('a', 'b', 'c', 'd')] },
        rows(
            { cells: [{ value: 1 }, { value: 2 }, { value: 3 }, { value: 4, style: { locked: false } }] },
            { cells: [{ value: 1 }, { value: 2, style: { locked: true } }] },
            { cells: [{ value: 'span', colspan: 3 }] },
            { cells: [{ value: 'tall', rowspan: 2 }, { value: 'tall', rowspan: 2 }] },
            { cells: [] },
        ),
        rows(row(5, 6, { date: '2026-03-04T00:00:00Z' }, 'd', 'past the columns')),
    ])
    add('columns-locked-without-protection', { columns: [{ locked: false }, { locked: false, wrap: true }] }, [
        rows({ cells: [{ value: 1, style: { locked: false } }, { value: 2 }] }),
        chunk('<tr data-locked="false"><td data-locked="false">2</td></tr>'),
    ])
    add('unlocked-span-fill', { protection: true }, [
        rows({ cells: [{ value: 'a', colspan: 2, style: { locked: false } }, { value: 'b', rowspan: 2, style: { locked: false } }] }, { cells: [{ value: 'c' }] }),
    ])
    add('unlocked-objects', { protection: true }, [{
        call: 'objects', objects: [{ name: 'a', amount: 1 }, { name: 'b', amount: 2 }],
        objectColumns: [{ key: 'name' }, { key: 'amount', format: '0.00', style: { locked: false } }],
    }])
    add('data-locked', { protection: true }, [{ call: 'header', html: '<tr><th data-locked="false">h</th></tr>' }, chunk(LOCKED_HTML)])
    add('data-locked-first-chunk', { protection: true }, [chunk(LOCKED_HTML)])
    add('data-locked-columns', { protection: true, columns: [{ locked: false }, { locked: false }, { locked: false }] },
        [chunk('<tr data-locked="true"><td>a</td><td data-locked="false">b</td></tr><tr><td>c</td></tr>')])
    add('data-locked-ignored', {}, [chunk(LOCKED_HTML)])
    add('protect-everything', {
        protection: { password: 'edit', allow: { autoFilter: true } }, autoFilter: true, freezeRows: 1,
        conditionalFormats: [cellRule(1), SCALE],
    }, [
        { call: 'header', rows: [{ cells: [{ value: 'a', list: ['x', 'y'] }, { value: 'b' }] }] },
        rows({ cells: [{ value: 'x', colspan: 2 }] }, { cells: [{ value: 'site', link: 'https://example.com' }, { value: 2 }] }),
        { call: 'addImage', cell: 'C1' },
    ])
}

function valueKinds() {
    return [
        5, -1.5, 0, 1e21, 1e-7, 9.999999999999999e307, -9.999999999999999e307, 2.2250738585072014e-308, -2.2250738585072014e-308,
        true, false, 'a', '', 'say "x" & <y>', { date: '2026-01-01T12:00:00Z' }, { formula: '$H$1' }, { formula: ' =$H$1+1 ' }, { formula: '==1' },
    ]
}

function formatCases(add) {
    add('formats-design', {
        conditionalFormats: [
            { type: 'cellValue', range: 'C2:C', operator: 'greaterThan', value: 1000, style: { color: '#9c0006', backgroundColor: '#ffc7ce', fontWeight: 'bold' } },
            { type: 'colorScale', range: 'D2:D', min: { color: '#f8696b' }, mid: { type: 'percentile', value: 50, color: '#ffeb84' }, max: { color: '#63be7b' } },
            { type: 'dataBar', range: 'E2:E', color: '#638ec6' },
        ],
    }, [numbers(900)])
    const operators = []
    for (const operator of OPERATORS) {
        const two = operator === 'between' || operator === 'notBetween'
        for (const value of valueKinds()) operators.push({ type: 'cellValue', range: 'A1:A3', operator, value, ...(two ? { value2: value } : {}), style: RED })
    }
    add('formats-operators', { conditionalFormats: operators, dateTimeZone: 'utc' }, [numbers(3)])
    add('formats-escapes', {
        conditionalFormats: [
            cellRule('say "x" & <y>'), cellRule('a\u0001b\tn\nl'), cellRule('_x0001_ _x0041_'), cellRule('_x0041_x0041_'),
            cellRule({ formula: 'IF(A1="<&>",1,"_x0001_")\u0002' }),
            { type: 'colorScale', range: 'A1:A3', min: { type: 'formula', value: { formula: '=LEN("a<b&c_x0041_")' }, color: '#fff' }, max: { color: '#000' } },
            cellRule('\u65e5\u672c \ud83d\ude00 \'quoted\''),
        ],
    }, [numbers(3)])
    const styleRule = style => ({ type: 'cellValue', range: 'A1:A3', operator: 'equal', value: 1, style })
    add('formats-styles', {
        conditionalFormats: [
            styleRule({ fontWeight: 'bold', italic: true, strike: true, underline: true, color: 'f00', backgroundColor: '80ff0000' }),
            styleRule({ fontWeight: 'normal', italic: false, strike: false, underline: false }),
            styleRule({ backgroundColor: '#FF0000' }), styleRule({ backgroundColor: 'f00' }), styleRule({ italic: true }),
            styleRule({ color: ' #00B050 ', backgroundColor: 'FFFFFF00' }),
            styleRule({ color: '#abc' }),
            cellRule(1, { stopIfTrue: true }), cellRule(1, { stopIfTrue: false }),
        ],
    }, [numbers(3)])
    add('formats-points', {
        dateTimeZone: 'utc',
        conditionalFormats: [
            { type: 'colorScale', range: 'A1:A3', min: { type: 'num', value: -3, color: '#fff' }, mid: { type: 'percent', value: 150, color: '#888' }, max: { type: 'formula', value: { formula: '$B$1' }, color: '#000' } },
            { type: 'colorScale', range: 'A1:A3', min: { type: 'min', color: '#fff' }, mid: { type: 'num', value: 0, color: '#888' }, max: { type: 'percentile', value: 100, color: '#000' } },
            { type: 'colorScale', range: 'A1:A3', min: { type: 'percentile', value: 0, color: '#fff' }, mid: { type: 'formula', value: { formula: '1' }, color: '#888' }, max: { type: 'percent', value: -5, color: '#000' } },
            { type: 'colorScale', range: 'A1:A3', min: { type: 'num', value: 5e-324, color: '#fff' }, max: { type: 'num', value: 1.7976931348623157e308, color: '#000' } },
            { type: 'colorScale', range: 'A1:A3', min: { type: 'num', value: { date: '2026-01-01T00:00:00Z' }, color: '#fff' }, max: { type: 'num', value: { date: '2026-01-03T18:00:00Z' }, color: '#000' } },
            { type: 'dataBar', range: 'B1:B', color: 'abc' },
        ],
    }, [numbers(3)])
    const open = [
        cellRule(1, { range: 'A1:B' }), cellRule(1, { range: 'A2:A' }), cellRule(1, { range: ['c5:d', 'A2:A', 'F1:F9', 'XFD1048576:XFD1048576'] }),
        { ...SCALE, range: 'B7:B' }, { type: 'dataBar', range: ['A1:A1', 'aa10:ab'], color: '#000' },
    ]
    for (const count of [0, 1, 5, 7]) add(`formats-open-${count}`, { conditionalFormats: open }, count === 0 ? [] : [numbers(count)])
    add('formats-nothing-written', { conditionalFormats: [cellRule(1, { range: 'A1:A' })] }, [])
    add('formats-skipped-rows', { conditionalFormats: [cellRule(1, { range: 'A1:A' })] }, [rows({ cells: [{ value: 1 }], skipRows: 4 })])
    add('formats-sheets', { conditionalFormats: [cellRule(1)] }, [
        sheet('one'), numbers(3),
        sheet('two'), numbers(3),
        sheet('three', { conditionalFormats: [SCALE, cellRule(2), cellRule(1, { style: { color: '#000' } })] }), numbers(3),
        sheet('four', { position: 0, conditionalFormats: [cellRule(3, { style: { color: '#000' } })] }), numbers(2),
    ])
    add('formats-first-sheet-removed', { conditionalFormats: [cellRule(1)] }, [sheet('one', { conditionalFormats: [] }), numbers(3)])
    add('formats-max-ranges', { conditionalFormats: [cellRule('x'.repeat(255), { range: new Array(64).fill('A1:A2') })] }, [numbers(3)])
    add('formats-long-formulas', { conditionalFormats: new Array(20).fill(cellRule({ formula: '=@ones:8192' })) }, [numbers(1)])
}

function conversionCases(add) {
    const protection = { password: 'edit', allow: { sort: true } }
    const conditionalFormats = [cellRule(0, { range: 'A2:A', operator: 'greaterThan' }), { type: 'dataBar', range: 'B2:B', color: '#638ec6' }]
    const options = { protection, conditionalFormats, columns: [{ locked: false }], sheetOverflow: 'newSheet', maxRows: 3 }
    add('convert-csv', options, [{ call: 'csv', input: 'a,b\n1,2\n3,4\n5,6\n7,8\n9,10\n' }])
    add('convert-json', options, [{ call: 'json', input: '[{"a":1,"b":2},{"a":3,"b":4},{"a":5,"b":6},{"a":7,"b":8},{"a":9,"b":10}]' }])
    add('convert-xls', options, [{ call: 'xls', input: '<table><tr><td>a</td><td>b</td></tr><tr><td>1</td><td></td></tr><tr><td></td><td>2</td></tr><tr><td>3</td><td>4</td></tr><tr><td>5</td><td>6</td></tr></table>' }])
}

export function rulesCases() {
    const cases = []
    const add = (name, options, steps) => cases.push({ name, options, steps })
    protectionCases(add)
    formatCases(add)
    conversionCases(add)
    return cases
}

export function badCases() {
    const base = cellRule(1)
    const scale = SCALE
    const bar = { type: 'dataBar', range: 'A1:A3', color: '#fff' }
    const rules = [
        { ...base, type: 'iconSet' },
        { ...base, operator: 'contains' },
        { ...base, range: 'A1' }, { ...base, range: '' }, { ...base, range: 'A:A' }, { ...base, range: 'A0:A3' }, { ...base, range: 'B1:A3' },
        { ...base, range: 'A3:A1' }, { ...base, range: 'A1:XFE3' }, { ...base, range: 'A1:A1048577' }, { ...base, range: 'A1048577:A' },
        { ...base, range: '$A$1:$A$3' }, { ...base, range: ['A1:A3', 'x'] }, { ...base, range: 'y'.repeat(100) }, { ...base, range: new Array(65).fill('A1:A2') },
        { ...base, value: { date: '1899-01-01T00:00:00Z' } }, { ...base, value: { formula: '  = ' } }, { ...base, value: { formula: '\u0001' } },
        { ...base, value: { formula: '1'.repeat(8193) } }, { ...base, value: 'x'.repeat(256) }, { ...base, value: '"'.repeat(256) },
        { ...base, value: 1e308 }, { ...base, value: -1e308 }, { ...base, value: 1e-310 }, { ...base, value: 5e-324 },
        { ...base, value: { formula: 'A1', result: 1 } },
        { ...base, operator: 'between' }, { ...base, operator: 'between', value2: 'x'.repeat(256) }, { ...base, operator: 'between', value2: 1e308 },
        { ...base, value2: 2 },
        { ...base, style: undefined }, { ...base, style: {} }, { ...base, style: { color: 'red' } }, { ...base, style: { backgroundColor: 'none' } },
        { ...base, style: { backgroundColor: '#ff00' } }, { ...base, style: { fontWeight: 'bolder' } },
        { ...scale, stopIfTrue: true }, { ...scale, style: RED }, { ...bar, stopIfTrue: true }, { ...bar, style: RED },
        { ...scale, mid: { color: '#fff' } }, { ...scale, mid: { type: 'min', color: '#fff' } },
        { ...scale, min: { type: 'max', color: '#fff' } }, { ...scale, max: { type: 'min', color: '#fff' } },
        { ...scale, min: { color: 'blue' } }, { ...scale, min: {} },
        { ...scale, min: { type: 'percentile', value: 100.5, color: '#fff' } }, { ...scale, min: { type: 'percentile', value: -1, color: '#fff' } },
        { ...scale, min: { type: 'formula', value: { formula: '' }, color: '#fff' } },
        { ...scale, min: { type: 'num', value: { date: '1899-01-01T00:00:00Z' }, color: '#fff' } },
        { ...bar, color: '' },
    ]
    const cases = rules.map(rule => ({ options: { conditionalFormats: [base, rule], dateTimeZone: 'utc' } }))
    const full = new Array(128).fill(cellRule({ formula: '@ones:8192' }))
    cases.push({ options: { conditionalFormats: [...full, cellRule('x')] } })
    cases.push({ options: { conditionalFormats: [...full, cellRule('x')], sheetName: 'Big' } })
    cases.push({ options: { conditionalFormats: new Array(1001).fill(base) } })
    return cases
}
