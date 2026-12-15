import { copyFileSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { strToU8, zipSync } from 'fflate'
import { FormulaValue, openWorkbook } from '@faber-eng/xlsx-tools'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'formulas')
const filesRoot = join(root, 'files')
const expectedRoot = join(root, 'expected')
const FIXED_TIME = new Date(2026, 0, 1)

const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PACKAGE_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'

function sheetXml(rows) {
    return `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="${MAIN}"><sheetData>${rows}</sheetData></worksheet>`
}

function buildXlsx(rows) {
    const parts = {
        '[Content_Types].xml': strToU8('<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>'),
        '_rels/.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/officeDocument" Target="xl/workbook.xml"/></Relationships>`),
        'xl/workbook.xml': strToU8(`<?xml version="1.0"?><workbook xmlns="${MAIN}" xmlns:r="${REL}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`),
        'xl/worksheets/sheet1.xml': strToU8(sheetXml(rows)),
        'xl/_rels/workbook.xml.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`),
    }
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

function spreadsheetMl(rows) {
    return Buffer.from(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="Sheet1"><Table>${rows}</Table></Worksheet></Workbook>`)
}

function number(formula, text, extra = '') {
    const attribute = formula === undefined ? '' : ` ss:Formula="${formula}"`
    return `<Cell${attribute}${extra}><Data ss:Type="Number">${text}</Data></Cell>`
}

function columnName(column) {
    let name = ''
    for (let value = column; value > 0; value = Math.floor((value - 1) / 26)) name = String.fromCharCode(65 + ((value - 1) % 26)) + name
    return name
}

function mastersOnePerRow(count, text) {
    let rows = ''
    for (let index = 1; index <= count; index++) {
        rows += `<row r="${index}"><c r="A${index}"><f t="shared" si="${index}" ref="A${index}:A1048576">${text(index)}</f><v>1</v></c></row>`
    }
    return rows
}

function childCells(count) {
    return '<c><f t="shared" si="0"/></c>'.repeat(count)
}

const cases = {}

function xlsx(name, rows) {
    cases[`${name}.xlsx`] = buildXlsx(rows)
}

function sml(name, rows) {
    cases[`${name}.xml`] = spreadsheetMl(rows)
}

xlsx('x-plain-kinds', '<row r="1"><c r="A1"><f>SUM(B1:B3)</f><v>6</v></c><c r="B1" t="str"><f>"a"&amp;"b"</f><v>ab</v></c><c r="C1" t="b"><f>TRUE()</f><v>1</v></c><c r="D1" t="e"><f>1/0</f><v>#DIV/0!</v></c><c r="E1" t="str"><f>"42"</f><v>42</v></c><c r="F1"><f>A2+1</f></c></row>')
xlsx('x-plain-no-result', '<row r="1"><c r="A1"><f>A2+1</f></c><c r="B1"><f>A2+1</f><v></v></c></row>')
xlsx('x-plain-equals-escapes', '<row r="1"><c r="A1"><f>=A2+1</f><v>1</v></c><c r="B1"><f>"_x0041_"</f><v>1</v></c><c r="C1"><f>==A1</f><v>1</v></c></row>')
xlsx('x-plain-empty-f', '<row r="1"><c r="A1"><f/><v>5</v></c><c r="B1"><f></f><v>6</v></c><c r="C1"><f>=</f><v>7</v></c></row>')
xlsx('x-plain-date-result', '<row r="1"><c r="A1" t="d"><f>DATE(2024,1,2)</f><v>2024-01-02T00:00:00Z</v></c><c r="B1" t="d"><f>X</f><v>bad date</v></c></row>')
xlsx('x-plain-sparse', '<row r="3"><c r="C3"><f>1+1</f><v>2</v></c></row><row r="5"><c r="B5"><f>A3</f></c></row>')
xlsx('x-plain-header-objects', '<row r="1"><c r="A1" t="str"><f>"Total"</f><v>Total</v></c><c r="B1"><f>1+1</f></c><c r="C1" t="str"><v>Name</v></c></row><row r="2"><c r="A2"><f>SUM(C2:C3)</f><v>9</v></c><c r="B2"><v>2</v></c><c r="C2" t="str"><v>x</v></c></row>')
xlsx('x-plain-text-and-nesting', '<row r="1"><c r="A1" t="inlineStr"><is><t>ab<f/>cd</t></is></c><c r="B1" t="str"><f>1</f><v>ab<f t="dataTable"/>cd</v></c><c r="C1"><f>A1<v/>+B1</f><v>1</v></c></row>')
xlsx('x-plain-limit-8192', `<row r="1"><c r="A1"><f>"${'x'.repeat(8190)}"</f><v>1</v></c></row>`)
xlsx('x-plain-limit-8193', `<row r="1"><c r="B5"><f>"${'x'.repeat(8191)}"</f><v>1</v></c></row>`)
xlsx('x-plain-utf16-limit', `<row r="1"><c r="A1"><f>"${'😀'.repeat(4095)}"</f><v>1</v></c></row>`)
xlsx('x-plain-utf16-over-limit', `<row r="1"><c r="A1"><f>"${'😀'.repeat(4096)}"</f><v>1</v></c></row>`)
xlsx('x-bad-number-in-formula-cell', '<row r="1"><c r="A1"><f>1+1</f><v>abc</v></c></row>')

xlsx('x-shared-basic', '<row r="1"><c r="B1"><f t="shared" ref="B1:C3" si="0">A1*$D$1+E$1</f><v>1</v></c><c r="C1"><f t="shared" si="0"/><v>2</v></c></row>' +
    '<row r="2"><c r="B2"><f t="shared" si="0"/><v>3</v></c><c r="C2"><f t="shared" si="0"/><v>4</v></c></row>' +
    '<row r="3"><c r="B3"><f t="shared" si="0"/><v>5</v></c></row>')
xlsx('x-shared-ref-error', '<row r="1"><c r="A1"><f t="shared" ref="A1:B1" si="0">Sheet2!XFD1+$A1</f><v>1</v></c><c r="B1"><f t="shared" si="0"/><v>2</v></c></row>')
xlsx('x-shared-own-text', '<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1+1</f><v>1</v></c></row><row r="2"><c r="B2"><f t="shared" si="0">A2+10</f><v>2</v></c></row>')
xlsx('x-shared-reuse-index', '<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1</f><v>1</v></c></row><row r="2"><c r="B2"><f t="shared" si="0"/><v>2</v></c></row>' +
    '<row r="3"><c r="B3"><f t="shared" ref="B3:B4" si="0">A3*2</f><v>3</v></c></row><row r="4"><c r="B4"><f t="shared" si="0"/><v>4</v></c></row>')
xlsx('x-shared-no-ref', '<row r="1"><c r="B1"><f t="shared" si="3">A1</f><v>1</v></c></row><row r="500"><c r="B500"><f t="shared" si="3"/><v>2</v></c></row>')
xlsx('x-shared-bad-ref-lives-on', '<row r="1"><c r="B1"><f t="shared" ref="nonsense" si="3">A1</f><v>1</v></c></row><row r="900"><c r="B900"><f t="shared" si="3"/><v>2</v></c></row>')
xlsx('x-shared-after-range-error', '<row r="1"><c r="B1"><f t="shared" ref="B1:B2" si="0">A1</f><v>1</v></c></row><row r="3"><c r="B3"><f t="shared" si="0"/><v>2</v></c></row>')
xlsx('x-shared-before-master-error', '<row r="1"><c r="B1"><f t="shared" si="3"/><v>1</v></c></row><row r="2"><c r="B2"><f t="shared" ref="B2:B3" si="3">A2</f><v>2</v></c></row>')
for (const [label, index] of [['letter', 'x'], ['negative', '-1'], ['exponent', '1e3'], ['long', '12345678901234567890'], ['over-max', '2147483648'], ['over-uint32', '4294967296'], ['over-ten-digits', '99999999999'], ['empty', '']]) {
    xlsx(`x-shared-bad-index-${label}-error`, `<row r="1"><c r="B1"><f t="shared" si="${index}">A1</f><v>1</v></c></row>`)
}
xlsx('x-shared-missing-index-error', '<row r="1"><c r="B1"><f t="shared">A1</f><v>1</v></c></row>')
xlsx('x-shared-max-index', '<row r="1"><c r="B1"><f t="shared" si="2147483647">A1</f><v>1</v></c></row>')
xlsx('x-shared-ranges-rows-columns', '<row r="2"><c r="B2"><f t="shared" ref="B2:D4" si="1">SUM(A:A)+SUM(1:1)+SUM($A$1:B2)+A$1+$A1+Sheet1!A1+\'My Sheet\'!B2+"A1"+Table1[[#This Row],[A1]]</f><v>1</v></c><c r="D4"><f t="shared" si="1"/><v>2</v></c></row>')
xlsx('x-shared-shift-up-error-refs', '<row r="5"><c r="C5"><f t="shared" ref="C5:C6" si="0">A1+B2:C3+$A$1</f><v>1</v></c></row><row r="6"><c r="C6"><f t="shared" si="0"/><v>2</v></c></row>')
xlsx('x-shared-shifted-over-8192', `<row r="1"><c r="A1"><f t="shared" si="0" ref="A1:XFD1">${'A1+'.repeat(2730)}</f><v>1</v></c><c r="XFD1"><f t="shared" si="0"/><v>1</v></c></row>`)
xlsx('x-shared-shifted-under-8192', `<row r="1"><c r="A1"><f t="shared" si="0" ref="A1:XFD1">${'A1+'.repeat(1500)}</f><v>1</v></c><c r="XFD1"><f t="shared" si="0"/><v>1</v></c></row>`)
xlsx('x-shared-65537-masters-error', mastersOnePerRow(65537, () => 'B1'))
xlsx('x-shared-bytes-limit-error', mastersOnePerRow(2200, () => `"${'x'.repeat(7990)}"`))
xlsx('x-shared-bytes-just-under', mastersOnePerRow(40, () => `"${'x'.repeat(7990)}"`))
{
    let rows = ''
    for (let index = 1; index <= 3000; index++) rows += `<row r="${index}"><c r="A${index}"><f t="shared" si="0" ref="A${index}:A1048576">${'"x"'.repeat(1)}+B${index}</f><v>1</v></c></row>`
    xlsx('x-shared-replace-index', rows)
}
{
    let rows = ''
    for (let index = 1; index <= 40; index++) rows += `<row r="${index}"><c r="A${index}"><f t="shared" si="${index % 5}" ref="A${index}:A60">B${index}</f><v>1</v></c></row>`
    rows += '<row r="41"><c r="A41"><f t="shared" si="1"/><v>1</v></c><c r="B41"><f t="shared" si="2"/><v>1</v></c></row>'
    xlsx('x-shared-groups-interleaved', rows)
}

xlsx('x-array-basic', '<row r="2"><c r="C2"><f t="array" ref="C2:C4">A2:A4*2</f><v>2</v></c></row><row r="3"><c r="C3"><v>4</v></c></row><row r="4"><c r="C4"><v>6</v></c></row>')
xlsx('x-array-lowercase-ref', '<row r="2"><c r="C2"><f t="array" ref="c2:c3">A2:A3</f><v>2</v></c></row>')
xlsx('x-array-single-and-neighbours', '<row r="1"><c r="C1"><f t="array" ref="C1:C2">A1:A2</f><v>1</v></c><c r="D1"><f>1+1</f><v>2</v></c></row><row r="2"><c r="C2"><v>4</v></c></row><row r="3"><c r="C3"><f t="array" ref="C3">1</f><v>1</v></c></row>')
xlsx('x-array-empty-text', '<row r="1"><c r="A1"><f t="array" ref="A1:A2"/><v>5</v></c></row>')
xlsx('x-array-no-ref-error', '<row r="2"><c r="C2"><f t="array">A2</f><v>2</v></c></row>')
for (const [label, range] of [['empty', ''], ['colon', 'C2:'], ['past-xfd', 'XFE1'], ['row-zero', 'A0'], ['past-row-limit', 'A1048577'], ['three-parts', 'A1:B2:C3'], ['word', 'x'], ['glued', 'A1B2'], ['dollar', '$C$2'], ['spaces', ' C2']]) {
    xlsx(`x-array-bad-range-${label}-error`, `<row r="2"><c r="C2"><f t="array" ref="${range}">A2</f><v>2</v></c></row>`)
}
xlsx('x-array-reversed-error', '<row r="4"><c r="C4"><f t="array" ref="C4:C2">1</f><v>1</v></c></row>')
xlsx('x-array-range-without-cell-error', '<row r="2"><c r="C2"><f t="array" ref="D9">1</f><v>1</v></c></row>')
xlsx('x-array-not-top-left-error', '<row r="3"><c r="C3"><f t="array" ref="C2:C4">1</f><v>1</v></c></row>')
xlsx('x-array-not-top-left-row-error', '<row r="1"><c r="B1"><f t="array" ref="A1:B2">1</f><v>1</v></c></row>')
xlsx('x-array-too-many-cells-error', '<row r="1"><c r="A1"><f t="array" ref="A1:XFD1048576">1</f><v>1</v></c></row>')
xlsx('x-array-overlap-error', '<row r="1"><c r="C1"><f t="array" ref="C1:C3">1</f><v>1</v></c></row><row r="2"><c r="C2"><f t="array" ref="C2:C4">1</f><v>1</v></c></row>')
xlsx('x-array-inside-plain-error', '<row r="1"><c r="C1"><f t="array" ref="C1:C3">1</f><v>1</v></c></row><row r="2"><c r="C2"><f>1+1</f><v>2</v></c></row>')
xlsx('x-array-inside-shared-error', '<row r="1"><c r="C1"><f t="array" ref="C1:D1">1</f><v>1</v></c><c r="D1"><f t="shared" si="0">1</f><v>1</v></c></row>')
xlsx('x-array-after-range-ok', '<row r="1"><c r="C1"><f t="array" ref="C1:C2">1</f><v>1</v></c></row><row r="2"><c r="C2"><v>3</v></c></row><row r="3"><c r="C3"><f>1+1</f><v>2</v></c></row>')
xlsx('x-array-same-row-adjacent', '<row r="1"><c r="A1"><f t="array" ref="A1:B1">1</f><v>1</v></c><c r="C1"><f t="array" ref="C1:D2">1</f><v>2</v></c></row><row r="2"><c r="A2"><f t="array" ref="A2">1</f><v>3</v></c></row>')
xlsx('x-array-cap-over-uint32-error', '<row r="1"><c r="A1"><f t="array" ref="A1:XFD262144">1</f><v>1</v></c></row>')
xlsx('x-array-cap-exact', '<row r="1"><c r="A1"><f t="array" ref="A1:XFD64">1</f><v>1</v></c></row>')
xlsx('x-array-wide-rows', '<row r="1"><c r="A1"><f t="array" ref="A1:XFD2">1</f><v>1</v></c></row><row r="3"><c r="A3"><f t="array" ref="A3:C3">1</f><v>1</v></c><c r="D3"><f t="array" ref="D3:E3">1</f><v>1</v></c></row>')
xlsx('x-array-wide-overlap-error', '<row r="1"><c r="B1"><f t="array" ref="B1:XFD2">1</f><v>1</v></c></row><row r="2"><c r="A2"><f t="array" ref="A2:B2">1</f><v>1</v></c></row>')
xlsx('x-off-inline-text-nesting', '<row r="1"><c r="A1" t="inlineStr"><is><t>ab<v>1</v>cd</t></is></c></row>')
xlsx('x-off-value-nesting', '<row r="1"><c r="A1" t="str"><v>ab<is><t>x</t></is>cd</v></c></row>')

xlsx('x-datatable', '<row r="1"><c r="B1"><f t="dataTable" ref="B1:B2" dt2D="0" dtr="0" r1="A1"/><v>7</v></c></row><row r="2"><c r="B2"><v>8</v></c></row>')

xlsx('x-amplification-400', `<row r="1"><c r="A1"><f t="shared" si="0">${'A1+'.repeat(70)}</f><v>1</v></c></row><row r="1048000">${childCells(100)}</row><row r="1048001">${childCells(100)}</row><row r="1048002">${childCells(100)}</row><row r="1048003">${childCells(100)}</row>`)
xlsx('x-amplification-rows-limit', `<row r="1"><c r="A1"><f t="shared" si="0">${'1:1+'.repeat(2047)}1:1</f><v>1</v></c></row><row r="1048000">${childCells(1000)}</row>${`<row>${childCells(1000)}</row>`.repeat(3)}`)
{
    let cells = `<c r="A1"><f t="shared" si="0" ref="A1:XFD1">${'A1+'.repeat(1500)}</f><v>1</v></c>`
    for (let column = 2; column <= 16383; column++) cells += `<c r="${columnName(column)}1"><f t="shared" si="0"/><v>1</v></c>`
    xlsx('x-row-text-limit-error', `<row r="1">${cells}</row>`)
}

sml('s-kinds', `<Row>${number('=1+2', '3')}<Cell ss:Formula="=&quot;a&quot;&amp;&quot;b&quot;"><Data ss:Type="String">ab</Data></Cell><Cell ss:Formula="=1=1"><Data ss:Type="Boolean">1</Data></Cell><Cell><Data ss:Type="Number">9</Data></Cell></Row>`)
sml('s-no-data-and-empty', `<Row><Cell ss:Formula="=RC[1]"/>${number('', '5')}${number('=', '6')}</Row>`)
sml('s-relative', `<Row ss:Index="5"><Cell ss:Index="2" ss:Formula="=R[-1]C+RC[2]+R[1]C[-1]"><Data ss:Type="Number">1</Data></Cell><Cell ss:Formula="=RC"><Data ss:Type="Number">2</Data></Cell></Row>`)
sml('s-absolute-mixed', `<Row ss:Index="4"><Cell ss:Index="4" ss:Formula="=R2C[1]+R[1]C3+R2C3"><Data ss:Type="Number">1</Data></Cell></Row>`)
sml('s-ranges-sheets', `<Row ss:Index="4"><Cell ss:Formula="=SUM(R[-3]C:R[-1]C)+SUM(R1C1:R2C2)+Sheet2!R[1]C+'My Sheet'!R1C1"><Data ss:Type="Number">1</Data></Cell></Row>`)
sml('s-rows-columns', `<Row ss:Index="5"><Cell ss:Index="3" ss:Formula="=SUM(R)+SUM(C)+SUM(R2)+SUM(C[-1])+SUM(C3)+SUM(R2:R3)+SUM(C1:C2)"><Data ss:Type="Number">1</Data></Cell></Row>`)
sml('s-text-lookalikes', `<Row ss:Index="2"><Cell ss:Index="2" ss:Formula="=&quot;R1C1&quot;&amp;&apos;R1C1&apos;!RC&amp;LOG10(R[1]C)+ROUND(1,2)+ROW()+COLUMN()+RC1+RCX+Rows"><Data ss:Type="Number">1</Data></Cell></Row>`)
sml('s-outside-sheet', `<Row ss:Index="2"><Cell ss:Index="2" ss:Formula="=R[-5]C+RC[-5]"><Data ss:Type="Number">1</Data></Cell></Row>`)
sml('s-merge-across', `<Row><Cell ss:MergeAcross="2"><Data ss:Type="Number">1</Data></Cell>${number('=RC[-1]', '2')}</Row>`)
sml('s-array-range', `<Row ss:Index="2">${number('=R[-1]C', '1', ' ss:ArrayRange="RC:R[2]C"')}</Row>`)
sml('s-array-bad-range-error', `<Row>${number('=1', '1', ' ss:ArrayRange="R[-5]C"')}</Row>`)
sml('s-array-not-top-left-error', `<Row ss:Index="2">${number('=1', '1', ' ss:ArrayRange="R[-1]C:RC"')}</Row>`)
sml('s-array-overlap-error', `<Row>${number('=1', '1', ' ss:ArrayRange="RC:R[2]C"')}</Row><Row>${number('=1', '1', ' ss:ArrayRange="RC:R[2]C"')}</Row>`)
sml('s-array-inside-error', `<Row>${number('=1', '1', ' ss:ArrayRange="RC:R[2]C"')}</Row><Row>${number('=1+1', '2')}</Row>`)
sml('s-array-value-inside-ok', `<Row>${number('=1', '1', ' ss:ArrayRange="RC:R[1]C"')}</Row><Row>${number(undefined, '2')}</Row><Row>${number('=1+1', '2')}</Row>`)
sml('s-limit-32767', `<Row>${number('=' + '1'.repeat(32767), '1')}</Row>`)
sml('s-limit-32769-error', `<Row>${number('=' + '1'.repeat(32769), '1')}</Row>`)
sml('s-r1c1-growth-error', `<Row ss:Index="1048576">${number('=' + 'R+'.repeat(16383) + 'R', '1')}</Row>`)
sml('s-r1c1-growth-under', `<Row ss:Index="1048576">${number('=' + 'R+'.repeat(1000) + 'R', '1')}</Row>`)
sml('s-header-objects', `<Row><Cell ss:Formula="=&quot;k&quot;"><Data ss:Type="String">key</Data></Cell></Row><Row>${number('=R[-1]C', '7')}</Row>`)
sml('s-bad-number-error', `<Row>${number('=1', 'abc')}</Row>`)

function encodeValue(value) {
    if (value === null) return null
    if (value instanceof FormulaValue) {
        const encoded = { formula: value.formula, result: encodeValue(value.result) }
        if (value.array !== undefined) encoded.array = value.array
        return encoded
    }
    if (value instanceof Date) return { date: Number.isNaN(value.getTime()) ? null : value.toISOString() }
    if (typeof value === 'number' && !Number.isFinite(value)) return { number: String(value) }
    return value
}

async function collect(workbook, sheet, options, shape) {
    const rows = []
    try {
        if (shape === 'rows') {
            for await (const row of workbook.rows(sheet, options)) rows.push({ number: row.number, values: row.values.map(encodeValue) })
        } else {
            for await (const object of workbook.objects(sheet, options)) {
                const pairs = []
                for (const key of Object.keys(object).sort()) pairs.push([key, encodeValue(object[key])])
                rows.push(pairs)
            }
        }
    } catch (error) {
        return { error: error.code ?? error.name }
    }
    return { rows }
}

async function expectedFor(file) {
    const workbook = await openWorkbook(file)
    try {
        const result = { sheets: workbook.sheets.map(sheet => ({ name: sheet.name, index: sheet.index, state: sheet.state })), reads: [] }
        for (const sheet of workbook.sheets) {
            result.reads.push({ sheet: sheet.index, mode: 'formulas', ...await collect(workbook, sheet.index, { formulas: true, dateTimeZone: 'utc' }, 'rows') })
            result.reads.push({ sheet: sheet.index, mode: 'formulas-serial', ...await collect(workbook, sheet.index, { formulas: true, dates: false, dateTimeZone: 'utc' }, 'rows') })
            result.reads.push({ sheet: sheet.index, mode: 'formulas-objects', ...await collect(workbook, sheet.index, { formulas: true, dateTimeZone: 'utc' }, 'objects') })
            result.reads.push({ sheet: sheet.index, mode: 'plain', ...await collect(workbook, sheet.index, { dateTimeZone: 'utc' }, 'rows') })
        }
        return result
    } finally {
        await workbook.close()
    }
}

rmSync(root, { recursive: true, force: true })
mkdirSync(filesRoot, { recursive: true })
mkdirSync(expectedRoot, { recursive: true })
const sourceRoot = join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures', 'read', 'formulas')
copyFileSync(join(sourceRoot, 'formulas.json'), join(root, 'excel-formulas.json'))
for (const name of ['formulas.xlsx', 'formulas.xml']) copyFileSync(join(sourceRoot, name), join(filesRoot, `excel-${name}`))

for (const [name, content] of Object.entries(cases)) writeFileSync(join(filesRoot, name), content)
for (const name of readdirSync(filesRoot).sort()) {
    const path = join(filesRoot, name)
    const result = await expectedFor(path)
    writeFileSync(join(expectedRoot, `${name}.json`), JSON.stringify(result) + '\n')
    const failed = result.reads.filter(read => read.error !== undefined).map(read => `${read.mode}:${read.error}`)
    console.log(name, failed.length === 0 ? 'ok' : failed.join(' '))
}
console.log(readdirSync(filesRoot).length, 'files')
