const EMOJI = '\u{1F600}'
const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const RELS = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PACKAGE_RELS = 'http://schemas.openxmlformats.org/package/2006/relationships'
const CONTENT = 'application/vnd.openxmlformats-officedocument.spreadsheetml'

const rich = (...runs) => ({ rich: runs })
const run = (text, format = {}) => ({ text, ...format })
const row = (...values) => ({ cells: values.map(value => ({ value })) })
const rows = (...list) => ({ call: 'rows', rows: list })
const chunk = html => ({ call: 'chunk', html })

const SETTINGS = rich(
    run('plain '), run('bold ', { bold: true }), run('italic ', { italic: true }), run('under ', { underline: true }),
    run('strike ', { strike: true }), run('red ', { color: '#c00000' }), run('big ', { fontSize: 26 }), run('small ', { fontSize: 8.555 }),
    run('2', { verticalAlign: 'superscript' }), run(' H'), run('2', { verticalAlign: 'subscript' }),
    run('all', { bold: true, italic: true, underline: true, strike: true, color: '80ff0000', fontSize: 14 }),
    run('off', { bold: false, italic: false, underline: false, strike: false }), run(' short', { color: 'abc' }),
)

const STYLE = { fontSize: 20, fontWeight: 'bold', color: '#0070C0', underline: true }

function alternating(count) {
    const runs = []
    for (let index = 0; index < count; index++) runs.push(index % 2 === 0 ? run('a', { bold: true }) : run('b'))
    return rich(...runs)
}

function objectCases(add) {
    add('settings', {}, [rows(row(SETTINGS), { cells: [{ value: SETTINGS, style: STYLE }] })])
    add('escapes', {}, [rows(row(
        rich(run('say "x" & <y>\u0001\u0008 _x0041_ tail', { bold: true }), run(' _x00'), run('42_', { italic: true }), run('_x005F_', { strike: true })),
        rich(run('_x00', { bold: true }), run('41_')),
        rich(run('\u0001', { bold: true }), run('a')),
        rich(run('\u0001', { bold: true })),
        rich(run('line\r\nbreak\ttab ', { italic: true }), run("'quote' \uFFFF")),
    ))])
    add('surrogates', {}, [rows(row(
        rich(run('a' + EMOJI, { bold: true }), run(EMOJI + 'b', { italic: true })),
        rich(run('a'.repeat(32764), { bold: true }), run(EMOJI + 'z')),
        rich(run('a'.repeat(32766), { bold: true }), run(EMOJI + 'z'), run('tail', { italic: true })),
        rich(run('a'.repeat(32765)), run(EMOJI, { bold: true }), run('z', { italic: true })),
    ))])
    add('no-format', {}, [rows(row(rich(run('a'), run('b<&"')), rich(), rich(run(''), run('', { bold: true })), rich(run('x'.repeat(40000)))))])
    add('runs-limit', {}, [rows(row(alternating(1023), alternating(1024)))])
    add('detect-numbers', { detectNumbers: true }, [rows(
        { cells: [{ value: rich(run('1', { bold: true }), run('2')) }] },
        { cells: [{ value: rich(run('1', { bold: true }), run('2')), type: 'number' }] },
        { cells: [{ value: rich(run('1', { bold: true }), run('2')), type: 'text' }] },
        { cells: [{ value: rich(run('2026-12-25', { bold: true })), type: 'date' }] },
        { cells: [{ value: rich(run('yes', { bold: true })), type: 'boolean' }] },
        { cells: [{ value: rich(run('x', { bold: true })), formula: 'B1' }] },
        { cells: [{ value: rich(run('x', { bold: true })), link: 'https://example.com' }] },
        { cells: [{ value: rich(run('x', { bold: true })), link: 'javascript:alert(1)' }] },
        { cells: [{ value: rich(run('x', { bold: true })), list: ['x', 'y'] }] },
    )])
    add('header-and-objects', { detectNumbers: true }, [
        { call: 'header', rows: [{ cells: [{ value: rich(run('1'), run('2', { italic: true })) }, { value: 'B' }] }] },
        { call: 'objects', objects: [{ a: rich(run('x', { bold: true }), run('y')), b: 'z' }], objectColumns: [{ key: 'a' }, { key: 'b', style: STYLE }] },
    ])
    add('layout', {
        protection: true, autoWidth: true, columns: [{ wrap: false }, { locked: false }, { width: 30, verticalAlign: 'top' }],
        conditionalFormats: [{ type: 'cellValue', range: 'A2:B', operator: 'equal', value: 'ab', style: { color: '#ff0000' } }],
    }, [
        { call: 'header', rows: [{ cells: [{ value: rich(run('H', { bold: true }), run('1')), list: ['x', 'y'] }, { value: 'B' }] }] },
        rows(
            { cells: [{ value: rich(run('a', { bold: true }), run('b')), colspan: 2 }, { value: rich(run('long '.repeat(30), { fontSize: 30 })) }] },
            { cells: [{ value: rich(run('c', { italic: true })), rowspan: 2 }, { value: rich(run('d', { italic: true })), style: { locked: false } }] },
            row(rich(run('e', { bold: true }))),
        ),
    ])
    for (const [name, options] of [['heights', {}], ['heights-columns', { columnWidths: [30, 12] }], ['heights-wrap-off', { columns: [{ wrap: false }] }], ['heights-max', { maxRowHeight: 100 }]]) {
        add(name, options, [rows(
            row(rich(run('a'.repeat(19)), run('a', { fontSize: 8 }))),
            row(rich(run('a'.repeat(19)), run('a', { fontSize: 30 }))),
            row('x', rich(run('a'.repeat(90), { fontSize: 30 }))),
            row(rich(run('a'.repeat(90), { fontSize: 409 }))),
            { cells: [{ value: rich(run('one\ntwo\nthree', { fontSize: 22 })), style: { fontSize: 12 } }] },
        )])
    }
    add('sample', { widthSampleRows: 2 }, [rows(row(alternating(40)), row('b'), row(alternating(8)))])
}

function htmlCases(add) {
    const options = { richText: true }
    const tags = ['b', 'strong', 'i', 'em', 'u', 'ins', 's', 'strike', 'del', 'sub', 'sup', 'B']
    add('html-tags', options, [chunk(`<tr>${tags.map(tag => `<td>a<${tag}>b</${tag}>c</td>`).join('')}</tr>`)])
    const style = 'color: rgb(255, 0, 0); font-weight: 700; font-style: italic; text-decoration: underline line-through; font-size: 14px'
    add('html-styles', options, [chunk('<tr>' + [
        `<span style="${style}">a</span>`, '<b><span style="font-weight: normal">a</span>b</b>', '<u style="color: blue !important">a</u>',
        '<b style="font-weight: normal">a</b><i>b</i>', '<u><span style="text-decoration: none">a</span></u>b', '<span class="bold" data-x="1">a</span>',
        '<span style="COLOR: RED; Font-Weight: BOLD">a</span>', '<span style="font-size: 1px">a</span><span style="font-size: 410px">b</span>',
        '<span style="font-size: 0.5px">a</span><span style="font-size:-3px">b</span>', '<span style="color: nothing; font-weight: thin; font-style: x">a</span>',
        '<i style="font-style: normal">a</i><span style="font-style: oblique">b</span>', '<span style="text-decoration-line: underline">a</span>',
    ].map(content => `<td>${content}</td>`).join('') + '</tr>')])
    add('html-nesting', options, [chunk('<tr><td><b><i>a</b>b</i>c</td><td>a</b></span><b>b</i></b>c</td>'
        + '<td><span style="color:red">a<span style="color:blue">b</span>c</span>d</td><td><b/>x</b>y</td><td><b><i>a</td><td>b</td><th><u>c</th><td>d</tr>')])
    add('html-spaces', options, [chunk('<tr><td><b>  </b>  <i> a </i> <u> </u>b <b>  </b>  </td><td> \n <b>x</b> </td><td><b> </b></td><td>a<br>b<b>c</b></td></tr>')])
    add('html-cut', options, [chunk(`<tr><td><i>${'a'.repeat(32760)}</i><b>${'b'.repeat(20)}</b><u>c</u></td><td><i>${'a'.repeat(32766)}</i><b>${EMOJI}</b></td>`
        + `<td><b>a${EMOJI}</b><i>${EMOJI}b</i></td><td>_x00<b>41_</b> _x0041_ &#1;<i>&#8;</i> &lt;&amp;&quot; &#xD83D;<b>&#xDE00;</b></td></tr>`)])
    for (const count of [1023, 1024, 1025, 1026, 3000]) {
        const html = '<b>a</b>b'.repeat(Math.floor(count / 2)) + (count % 2 === 1 ? '<b>a</b>' : '')
        add(`html-runs-${count}`, options, [chunk(`<tr><td>${html}</td><td>${html}</td></tr>`)])
    }
    for (const open of [255, 256, 257, 300]) {
        add(`html-open-${open}`, options, [chunk('<tr><td>' + '<span>'.repeat(open - 1) + '<b>x</b>y' + '</span>'.repeat(open - 1) + 'z</td></tr>')])
    }
    add('html-open-deep', options, [chunk('<tr><td>' + '<b>'.repeat(256) + '<b><i>x</i></b>' + '</b>'.repeat(255) + 'y</b>z</td></tr>')])
    add('html-attributes', { richText: true, detectNumbers: true }, [
        { call: 'header', html: '<tr><th data-type="number"><b>Qty</b></th><th style="font-size:20px"><b>Head</b> x</th></tr>' },
        chunk('<tr><td data-type="text"><b>a</b></td><td data-value="v"><b>a</b></td><td data-formula="B1"><b>a</b></td><td><a href="https://example.com"><b>a</b></a></td>'
            + '<td data-format="0.00"><b>a</b></td><td><b>1</b>2</td><td><b>about</b> 12</td><td data-type="bogus"><b>a</b></td><td><a href="#x"><b>a</b></a></td></tr>'
            + '<tr style="color:green; font-weight:bold"><td colspan="2"><b>a</b><span style="font-weight:400">b</span></td><td data-list="p,q"><i>p</i></td></tr>'),
    ])
    add('html-nested-table', options, [chunk('<table><tr><td><b>a<table><tr><td><i>b</i></td></tr></table>c</b>d</td></tr></table><p><b>out</b></p><table><tr><td>e</td></tr></table>')])
    add('html-off', {}, [chunk('<tr><td style="font-size:20px">a <b>b</b> <span style="color:red">c</span></td></tr>')])
}

function random(seed) {
    let state = seed >>> 0
    return limit => {
        state = (Math.imul(state, 1664525) + 1013904223) >>> 0
        return Math.floor(state / 4294967296 * limit)
    }
}

const PIECES = ['a', 'B ', ' ', '  ', '\n', 'é', EMOJI, '€', '_x00', '41_', '_x005F_', '&amp;', '&lt;', '"', '&#1;', '1', '.', '漢']
const TAGS = ['b', 'strong', 'i', 'em', 'u', 'ins', 's', 'strike', 'del', 'sub', 'sup', 'span']
const DECLARATIONS = [
    'color:#c00000', 'color: red', 'color:rgba(1,2,3,0)', 'font-weight:bold', 'font-weight:normal', 'font-weight:600', 'font-style:italic',
    'font-style:normal', 'text-decoration:none', 'text-decoration: underline', 'text-decoration:line-through', 'font-size:9px', 'font-size:40pt', 'font-size:x',
]
const CELL_STYLES = ['', ' style="font-size:24px"', ' style="font-weight:bold; color:blue"', ' style="text-decoration:underline; font-size:8px"']

function randomHtml(next) {
    let html = ''
    const count = next(30)
    for (let index = 0; index < count; index++) {
        const choice = next(10)
        if (choice < 4) html += PIECES[next(PIECES.length)]
        else if (choice < 7) {
            const tag = TAGS[next(TAGS.length)]
            const style = next(3) === 0 || tag === 'span' ? ` style="${DECLARATIONS[next(DECLARATIONS.length)]};${DECLARATIONS[next(DECLARATIONS.length)]}"` : ''
            html += `<${tag}${style}>`
        } else html += `</${TAGS[next(TAGS.length)]}>`
    }
    return html
}

function randomRun(next) {
    let text = ''
    const length = next(4)
    for (let index = 0; index < length; index++) text += PIECES[next(PIECES.length)]
    const format = {}
    for (const key of ['bold', 'italic', 'underline', 'strike']) if (next(5) === 0) format[key] = next(2) === 0
    if (next(6) === 0) format.color = ['#ff0000', '00ff00', '#abc', '11223344'][next(4)]
    if (next(8) === 0) format.fontSize = [1, 7.25, 11, 30, 409][next(5)]
    if (next(10) === 0) format.verticalAlign = next(2) === 0 ? 'superscript' : 'subscript'
    return run(text, format)
}

function randomCases(add) {
    for (let seed = 1; seed <= 12; seed++) {
        const next = random(seed * 7919)
        let html = ''
        for (let index = 0; index < 30; index++) html += `<tr><td${CELL_STYLES[next(CELL_STYLES.length)]}>${randomHtml(next)}</td><td>${randomHtml(next)}</td></tr>`
        add(`random-html-${seed}`, { richText: true }, [chunk(html)])
    }
    const styles = [undefined, STYLE, { fontSize: 14 }, { fontWeight: 'bold', underline: true }]
    for (let seed = 1; seed <= 6; seed++) {
        const next = random(seed * 104729)
        const list = []
        for (let index = 0; index < 30; index++) {
            const runs = []
            const count = next(8)
            for (let position = 0; position < count; position++) runs.push(randomRun(next))
            list.push({ cells: [{ value: rich(...runs), style: styles[next(styles.length)] }] })
        }
        add(`random-runs-${seed}`, {}, [rows(...list)])
    }
}

const TEMPLATE_STYLES = '<fonts count="7"><font><sz val="11"/><name val="Calibri"/></font>'
    + '<font><b/><i val="0"/><u val="double"/><sz val="20"/><color theme="4" tint="-0.25"/><name val="Arial"/><family val="2"/><scheme val="none"/></font>'
    + '<font><i/><strike/><vertAlign val="superscript"/><sz val="14"/><color rgb="FF00FF00"/><name val="A &amp; B"/></font>'
    + '<font><b val="false"/><i val="true"/><strike val="off"/><u val="none"/><vertAlign val="baseline"/><color indexed="10" extra="1"/><name val="' + 'N'.repeat(80) + '"/><charset val="1"/></font>'
    + '<font><u/><color auto="1"/><sz val="9.5"/><name val="&lt;x&gt; &quot;y&quot;"/><family val="1"/><charset val="2"/><scheme val="minor"/></font>'
    + '<font/><font><color/></font></fonts>'
    + '<fills count="1"><fill><patternFill patternType="none"/></fill></fills><borders count="1"><border/></borders>'
    + '<cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="8"><xf fontId="0"/><xf fontId="1" applyFont="1"/><xf fontId="2" applyFont="1"/>'
    + '<xf fontId="3" applyFont="1"/><xf fontId="4" applyFont="1"/><xf fontId="5"/><xf fontId="99"/><xf/></cellXfs>'
    + '<dxfs count="1"><dxf><font><b/><sz val="50"/></font></dxf></dxfs>'

function templateParts(prefix) {
    const name = prefix === '' ? '' : `${prefix}:`
    const xmlns = prefix === '' ? 'xmlns' : `xmlns:${prefix}`
    const prefixed = xml => xml.replace(/<(\/?)/g, `<$1${name}`)
    const cell = (reference, style, text) => `<c r="${reference}" s="${style}" t="inlineStr"><is><t>${text}</t></is></c>`
    const markers = ['A', 'B', 'C', 'D', 'E', 'F', 'G'].map((column, index) => cell(`${column}2`, index + 1, `{{k${index + 1}}}`)).join('')
    const sheetRows = `<row r="1">${cell('A1', 0, '{{title}}')}</row><row r="2">${markers}</row>`
    const root = (element, content, extra = '') => `<?xml version="1.0"?><${name}${element} ${xmlns}="${MAIN}"${extra}>${prefixed(content)}</${name}${element}>`
    const relation = (id, type, target) => `<Relationship Id="${id}" Type="${RELS}/${type}" Target="${target}"/>`
    const relations = list => `<?xml version="1.0"?><Relationships xmlns="${PACKAGE_RELS}">${list}</Relationships>`
    return {
        '[Content_Types].xml': '<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
            + '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>'
            + `<Override PartName="/xl/workbook.xml" ContentType="${CONTENT}.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="${CONTENT}.worksheet+xml"/>`
            + `<Override PartName="/xl/styles.xml" ContentType="${CONTENT}.styles+xml"/></Types>`,
        '_rels/.rels': relations(relation('rId1', 'officeDocument', 'xl/workbook.xml')),
        'xl/workbook.xml': root('workbook', '<sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>', ` xmlns:r="${RELS}"`),
        'xl/_rels/workbook.xml.rels': relations(relation('rId1', 'worksheet', 'worksheets/sheet1.xml') + relation('rId2', 'styles', 'styles.xml')),
        'xl/worksheets/sheet1.xml': root('worksheet', `<sheetData>${sheetRows}</sheetData>`),
        'xl/styles.xml': root('styleSheet', TEMPLATE_STYLES),
    }
}

export function templateSources() {
    return { plain: templateParts(''), prefixed: templateParts('x') }
}

function templateCases(cases) {
    const value = rich(run('a'), run('b', { strike: false, italic: true }), run('c', { bold: false, underline: false, color: '#ff0000', fontSize: 9 }), run(' _x0041_', { verticalAlign: 'subscript' }))
    const seven = [value, value, value, value, value, value, value]
    const object = {}
    seven.forEach((item, index) => { object[`k${index + 1}`] = item })
    const html = '<tr>' + seven.map(() => '<td><span style="color:#123456">h</span><b>i</b></td>').join('') + '</tr>'
    for (const template of ['plain', 'prefixed']) {
        cases.push({
            name: `template-${template}`, template, options: { values: { title: 'T' }, richText: true },
            steps: [
                rows(row(...seven), row(rich(), rich(run('', { bold: true })), rich(run('no format')), '1'), row(rich(run('x', { bold: true })))),
                { call: 'objects', objects: [object, { k1: rich(run('only', { italic: true })) }] },
                chunk(html),
            ],
        })
        cases.push({ name: `template-${template}-numbers`, template, options: { values: { title: 'T' }, detectNumbers: true }, steps: [rows(row(rich(run('1', { bold: true })), rich(run('2026', { italic: true }))))] })
    }
}

export function richTextCases() {
    const cases = []
    const add = (name, options, steps) => cases.push({ name, options, steps })
    objectCases(add)
    htmlCases(add)
    randomCases(add)
    templateCases(cases)
    return cases
}
