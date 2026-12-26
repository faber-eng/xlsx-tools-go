const EMOJI = '\u{1F600}'
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpkkwAAAABJRU5ErkJggg=='

const run = (text, format = {}) => ({ text, ...format })
const rich = (...runs) => ({ rich: runs })
const noted = (value, note = 'n') => ({ value, note: typeof note === 'string' ? { text: note } : note })
const plain = value => ({ value })
const row = (...cells) => ({ cells })
const rows = (...list) => ({ call: 'rows', rows: list })
const chunk = html => ({ call: 'chunk', html })
const sheet = name => ({ call: 'sheet', name })

function random(seed) {
    let state = seed
    return limit => {
        state = (state * 48271) % 2147483647
        return state % limit
    }
}

function randomRows(seed) {
    const next = random(seed)
    const list = []
    for (let index = 0; index < 120; index++) {
        const cells = []
        for (let column = 0; column < 6; column++) {
            if (next(6) === 0) {
                const note = { text: `n${index}`, width: 20 + next(981), height: 20 + next(981), visible: next(4) === 0, author: `a${next(5)}` }
                cells.push(noted('v', note))
            } else if (next(8) === 0) {
                cells.push({ value: 'word '.repeat(next(60)), style: { fontSize: 6 + next(60) } })
            } else {
                cells.push(plain('v'))
            }
        }
        const item = { cells }
        if (next(5) === 0) item.skipRows = 1 + next(30)
        list.push(item)
    }
    return list
}

export function commentCases() {
    const cases = []
    const add = (name, options, steps) => cases.push({ name, options, steps })

    add('sample', { autoWidth: false }, [rows(row(plain('a')), row(plain('b'), noted(42, { text: 'Check this value', author: 'Ann' })))])

    const values = [
        'text', 42, -0.5, true, null, { date: '2026-01-02T03:04:05Z' }, { formula: '1+1', result: 2 }, { link: 'https://example.com/', text: 'go' },
        rich(run('a', { bold: true }), run('b')), { link: 'javascript:alert(1)', text: 'no' }, { link: 'https://example.com/' },
        { formula: 'A1', result: 'x' }, '',
    ]
    add('values', {}, [rows(row(...values.map(value => noted(value))), row(...values.map(plain)))])

    add('runs', {}, [rows(row(
        noted('x', { rich: [run('one '), run('two ', { bold: true }), run('three '), run('four', { color: '#c00000', fontSize: 14 })] }),
        noted('y', { rich: [run('a', { italic: true }), run('b'), run('c', { underline: true, strike: true }), run('d', { verticalAlign: 'superscript' })] }),
        noted('z', { rich: [run('no '), run('format')] }),
        noted('w', { rich: [run('off', { bold: false }), run('after'), run('2', { verticalAlign: 'subscript' })] }),
        { value: rich(run('cell', { bold: true })), style: { fontSize: 20 }, note: { rich: [run('note', { italic: true }), run(' plain')] } },
    ))])

    const nasty = 'a_x0041_b ]]> & <v> \u0001\uffff "q"\ttab\r\nline'
    add('escapes', {}, [rows(row(
        noted(1, { text: nasty, author: nasty }),
        noted(2, { rich: [run('_x0041_', { bold: true }), run('_x00'), run('42_')], author: '<x:Row>9</x:Row>' }),
        noted(3, { text: '\u0001' }),
        noted(4, { rich: [run('\u0001', { bold: true })] }),
        noted(5, { rich: [run('\u0001', { bold: true }), run('a')] }),
    ))])

    const lengths = [[32766, ''], [32767, ''], [32768, ''], [32766, EMOJI], [32765, EMOJI]]
    add('lengths', { autoWidth: false }, [rows(
        ...lengths.map(([length, tail]) => row(noted(1, 't'.repeat(length) + tail))),
        row(...[254, 255, 256].map(length => noted(1, { text: 'n', author: 'a'.repeat(length) })), noted(1, { text: 'n', author: 'a'.repeat(254) + EMOJI })),
    )])

    add('sizes', { columnWidths: [10] }, [rows(
        ...[20, 21, 999, 1000].map(size => row(noted(1, { text: 'n', width: size, height: size }))),
        row(noted(1, { text: 'n', visible: true }), noted(2, { text: 'n', width: 300 }), noted(3, { text: 'n', height: 33 })),
    )])

    for (const [name, options] of [['narrow', { columnWidths: [0.1, 0.1, 80, 0.1, 3, 0.01, 0.01, 255] }], ['calculated', { widthSampleRows: 2 }], ['no-widths', { autoWidth: false }]]) {
        add(`widths-${name}`, options, [rows(
            row(noted('abc', { text: 'a long note '.repeat(5), width: 1000, height: 200 }), plain('second column text'), noted('c', { text: 'n', width: 20 })),
            row(plain('a'.repeat(70)), noted('b', { text: 'n', width: 500 }), plain('c'), plain('d'), noted('e', { text: 'n', width: 700 })),
            row(plain('x'), plain('y'), plain('z'), noted('w', { text: 'n', width: 90 })),
        )])
    }

    add('random-1', {}, [rows(...randomRows(1))])
    add('random-2', { columnWidths: [0.1, 0.1, 80, 0.1, 3] }, [rows(...randomRows(7))])
    add('random-3', { autoWidth: false, maxRowHeight: 60 }, [rows(...randomRows(99))])

    add('queue', {}, [
        rows(row(noted('a', { text: 'n', height: 1000 }), noted('b', { text: 'n', height: 20 }), noted('c', { text: 'n', height: 400 }))),
        rows({ skipRows: 7, cells: [noted('d', { text: 'n', height: 90 })] }),
        rows(row({ value: 'tall', style: { fontSize: 100 } })),
        rows({ skipRows: 40, cells: [noted('e', { text: 'n', height: 333 })] }),
    ])

    add('last-column', { autoWidth: false }, [rows(
        { sparse: true, pad: 16383, cells: [noted('XFD', { text: 'n', width: 300 })] },
        { sparse: true, pad: 16380, cells: [noted('near', { text: 'n', width: 300 }), noted('fits', { text: 'n', width: 20 })] },
    )])

    add('last-rows', { autoWidth: false }, [rows(
        { skipRows: 1048576 - 62, cells: [{ value: 'tall', style: { fontSize: 60 } }] },
        { skipRows: 55, cells: [noted('near', { text: 'a', height: 400 })] },
        row({ value: 'tall', style: { fontSize: 60 } }),
        row({ value: 'tall', style: { fontSize: 30 } }),
        row(plain('x')), row(plain('x')),
        row(noted('last', { text: 'b', height: 1000 })),
    )])
    add('last-row', {}, [rows({ skipRows: 1048575, cells: [noted('a', { text: 'n', height: 20 })] })])

    add('tail-then-none', { autoWidth: false }, [
        rows({ skipRows: 1048576 - 70, cells: [plain('a')] }, row(plain('b'))),
        sheet('two'),
        rows(row(noted('c'))),
    ])

    for (const count of [1023, 1024, 1025]) {
        add(`blocks-${count}`, {}, [
            rows({ repeat: count, cells: [noted('v')] }),
            sheet('two'), rows(row(noted(1))),
            sheet('three'), rows(row(plain('no comment'))),
            sheet('four'), rows(row(noted(1))),
        ])
    }

    const authored = []
    for (let index = 0; index < 1024; index++) authored.push(row(noted(1, { text: 'n', author: `a${index % 1000}` }), noted(1, { text: 'n', author: `a${index}` })))
    add('authors', {}, [rows(...authored), sheet('two'), rows(row(noted(1, { text: 'n', author: 'a1' })))])

    add('header-and-objects', {}, [
        { call: 'header', rows: [{ cells: [noted('Head', 'on the header'), plain('B')] }] },
        { call: 'objects', objects: [{ a: noted({ link: 'https://example.com/' }, 'link'), b: noted('o', 'object') }], objectColumns: [{ key: 'a' }, { key: 'b' }] },
        sheet('two'),
        rows({ sparse: true, cells: [plain(null), noted(null, 'on a sparse empty cell')] }),
        rows({ cells: [{ value: 'area', colspan: 3, rowspan: 2, note: { text: 'on an area' } }] }, row(plain('x'))),
    ])

    add('empty', {}, [
        rows(row(noted('a', ''), noted('b', { rich: [], author: 'Ann' }))),
        chunk('<tr><td data-comment="">c</td><td data-comment-author="Ann" data-comment-width="100">d</td></tr>'),
    ])

    add('html', { richText: true, detectNumbers: true }, [
        { call: 'header', html: '<tr><th data-comment="head" data-comment="second">H</th><th>I</th></tr>' },
        chunk('<tr><td data-comment="Check &amp; &lt;b&gt;&#10;twice" data-comment-author="Ann &quot;A&quot;" data-comment-width="240" data-comment-height="120px">42</td>'
            + '<td data-comment="on rich"><b>bold</b> x</td><td data-comment="  spaces  " DATA-COMMENT-AUTHOR=" a ">  t  </td></tr>'
            + '<tr><td colspan="2" rowspan="2" data-comment="area" data-value="7" data-type="number">x</td></tr><tr><td>y</td></tr>'
            + '<tr><td data-comment="on a link"><a href="https://example.com/">go</a></td><td data-comment="on a formula" data-formula="B1">1</td>'
            + '<td data-comment="list" data-list="p,q">p</td><th data-comment="th">h</th></tr>'),
    ])
    add('html-sizes', {}, [chunk(['19', '1001', 'abc', '', '-20', '30.5', ' 40 ', '50PX', '000100', '1000', '20']
        .map((size, index) => `<tr><td data-comment="n${index}" data-comment-width="${size}" data-comment-height="${size}">a</td></tr>`).join(''))])

    const image = { base64: PNG, width: 40, height: 40 }
    const chart = { call: 'chart', cell: 'F5', values: 'B1:B2' }
    add('drawings', { protection: true, conditionalFormats: [{ type: 'dataBar', range: 'B1:B', color: '#638ec6' }] }, [
        rows(row(noted('a'), plain(1), { value: 'v', image }), row(plain('b'), plain(2))),
        chart,
        sheet('two'), rows(row(noted('second'))),
        sheet('three'), rows(row({ value: 'v', image })),
        sheet('four'), rows(row(plain('a'), plain(1))), chart, rows(row(noted('after the chart'))),
        sheet('five'), rows(row(noted('before the chart'), plain(1))), chart,
    ])

    return cases
}
