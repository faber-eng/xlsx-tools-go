import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate'
import { openTemplate } from '@faber-eng/xlsx-tools'
import { ACCEPTED, DECLARATIONS, DECLARATIONS_ACCEPTED, ORDER, REFUSED } from './strict-xml-cases.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'conformance', 'template')
const fixtureFolder = process.env.XLSX_TOOLS_TEMPLATE_FIXTURES ?? join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures', 'template')

const MAIN_NS = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL_NS = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PKG_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'
const CT = 'application/vnd.openxmlformats-officedocument'
const WORKSHEET = `${CT}.spreadsheetml.worksheet+xml`

function rels(extra) {
    return `<?xml version="1.0"?><Relationships xmlns="${PKG_REL}">${extra}</Relationships>`
}

function inline(reference, text, style = 0) {
    return `<c r="${reference}" s="${style}" t="inlineStr"><is><t>${text}</t></is></c>`
}

function buildPackage({ parts, overrides = {}, mainType }) {
    let overrideXml = `<Override PartName="/xl/workbook.xml" ContentType="${mainType ?? `${CT}.spreadsheetml.sheet.main+xml`}"/>`
    for (const [part, type] of Object.entries(overrides)) overrideXml += `<Override PartName="/${part}" ContentType="${type}"/>`
    const files = {
        '[Content_Types].xml': strToU8(`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>${overrideXml}</Types>`),
        '_rels/.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PKG_REL}"><Relationship Id="rId1" Type="${REL_NS}/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
    }
    for (const [name, text] of Object.entries(parts)) files[name] = strToU8(text)
    return Buffer.from(zipSync(files, { mtime: 315532800000 + 86400000 }))
}

const STYLES = `<?xml version="1.0"?><styleSheet xmlns="${MAIN_NS}"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"><alignment horizontal="center"/></xf></cellXfs></styleSheet>`

function anchor(row, id) {
    return `<xdr:twoCellAnchor><xdr:from><xdr:col>5</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${row}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from><xdr:to><xdr:col>9</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${row + 3}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to><xdr:graphicFrame macro=""><xdr:nvGraphicFramePr><xdr:cNvPr id="${id}" name="Chart ${id}"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr><xdr:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/></xdr:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId1"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/></xdr:twoCellAnchor>`
}

function fullTemplate({ mainType, sheet1Rows, sheet2: sheet2Text, extraParts = {}, extraOverrides = {} } = {}) {
    const rows = sheet1Rows ?? `<row r="1">${inline('A1', 'Report')}</row>`
        + `<row r="2" ht="20" customHeight="1">${inline('A2', 'Customer: {{customer}}')}${inline('C2', '{{customer}}')}</row>`
        + `<row r="4">${inline('A4', 'Date')}${inline('B4', 'Item')}${inline('C4', 'Qty')}${inline('D4', 'Double')}</row>`
        + `<row r="5" ht="18" customHeight="1">${inline('A5', '{{date}}', 1)}${inline('B5', '{{item}}')}${inline('C5', '{{qty}}')}<c r="D5" s="2"><f>C5*2</f></c><c r="E5"><v>7</v></c></row>`
        + `<row r="6">${inline('A6', 'Total')}<c r="C6"><f>SUM(C5:C5)</f></c><c r="D6"><f>$C$6+C6</f></c></row>`
    const tail = `</sheetData><mergeCells count="2"><mergeCell ref="A1:C1"/><mergeCell ref="A6:B6"/></mergeCells>`
        + `<conditionalFormatting sqref="A5:C5"><cfRule type="expression" dxfId="0" priority="1"><formula>$C5&gt;$C$6</formula></cfRule></conditionalFormatting>`
        + `<dataValidations count="1"><dataValidation type="whole" sqref="C5"><formula1>0</formula1></dataValidation></dataValidations>`
        + `<drawing r:id="rId1"/><tableParts count="1"><tablePart r:id="rId2"/></tableParts></worksheet>`
    const sheet2 = sheet2Text ?? `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData><row r="1"><c r="A1"><f>Data!C6*2</f></c><c r="B1"><f>SUM(Data!C5:C5)</f></c><c r="C1"><f>Data!C3</f></c></row></sheetData></worksheet>`
    const table = `<?xml version="1.0"?><table xmlns="${MAIN_NS}" id="1" name="Sales" displayName="Sales" ref="A4:C5"><autoFilter ref="A4:C5"/><tableColumns count="3"><tableColumn id="1" name="date"/><tableColumn id="2" name="item"/><tableColumn id="3" name="qty"/></tableColumns></table>`
    const chart = `<?xml version="1.0"?><c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart><c:plotArea><c:barChart><c:ser><c:val><c:numRef><c:f>Data!$C$5:$C$5</c:f><c:numCache><c:ptCount val="1"/><c:pt idx="0"><c:v>1</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser><c:ser><c:val><c:numRef><c:f>Data!$C$1:$C$3</c:f><c:numCache><c:ptCount val="1"/></c:numCache></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`
    const drawing = `<?xml version="1.0"?><xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="${REL_NS}">${anchor(0, 2)}${anchor(7, 3)}</xdr:wsDr>`
    return buildPackage({
        mainType,
        overrides: {
            'xl/worksheets/sheet1.xml': WORKSHEET,
            'xl/worksheets/sheet2.xml': WORKSHEET,
            'xl/styles.xml': `${CT}.spreadsheetml.styles+xml`,
            'xl/tables/table1.xml': `${CT}.spreadsheetml.table+xml`,
            'xl/charts/chart1.xml': `${CT}.drawingml.chart+xml`,
            'xl/drawings/drawing1.xml': `${CT}.drawing+xml`,
            'xl/calcChain.xml': `${CT}.spreadsheetml.calcChain+xml`,
            ...extraOverrides
        },
        parts: {
            'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/><sheet name="Summary" sheetId="2" r:id="rId2"/></sheets><definedNames><definedName name="Total">Data!$C$6</definedName><definedName name="_xlnm.Print_Area" localSheetId="0">Data!$A$1:$C$6</definedName><definedName name="Header">Data!$A$1:$D$4</definedName></definedNames><calcPr calcId="191029"/></workbook>`,
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${REL_NS}/worksheet" Target="worksheets/sheet2.xml"/><Relationship Id="rId3" Type="${REL_NS}/styles" Target="styles.xml"/><Relationship Id="rId4" Type="${REL_NS}/calcChain" Target="calcChain.xml"/>`),
            'xl/worksheets/sheet1.xml': `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><dimension ref="A1:D6"/><sheetData>` + rows + tail,
            'xl/worksheets/sheet2.xml': sheet2,
            'xl/worksheets/_rels/sheet1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/drawing" Target="../drawings/drawing1.xml"/><Relationship Id="rId2" Type="${REL_NS}/table" Target="../tables/table1.xml"/>`),
            'xl/styles.xml': STYLES,
            'xl/tables/table1.xml': table,
            'xl/charts/chart1.xml': chart,
            'xl/drawings/drawing1.xml': drawing,
            'xl/drawings/_rels/drawing1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/chart" Target="../charts/chart1.xml"/>`),
            'xl/calcChain.xml': `<?xml version="1.0"?><calcChain xmlns="${MAIN_NS}"><c r="D5" i="1"/></calcChain>`,
            'docProps/app.xml': '<?xml version="1.0"?><Properties/>',
            ...extraParts
        }
    })
}

function twoAreaTemplate() {
    const rows = `<row r="1"><c r="A1"><f>SUM(B5:B5)+SUM(B10:B10)</f></c></row>`
        + `<row r="2"><c r="A2"><f>HiddenTotal*2</f></c></row>`
        + `<row r="5">${inline('A5', '{{sales.item}}')}${inline('B5', '{{sales.amount}}')}<c r="C5"><f>B5/$B$6</f></c></row>`
        + `<row r="6">${inline('A6', 'Sales total')}<c r="B6"><f>SUM(B5:B5)</f></c></row>`
        + `<row r="10">${inline('A10', '{{costs.item}}')}${inline('B10', '{{costs.amount}}')}</row>`
        + `<row r="11">${inline('A11', 'Costs total')}<c r="B11"><f>SUM(B10:B10)</f></c></row>`
    return buildPackage({
        overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET },
        parts: {
            'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets><definedNames><definedName name="HiddenTotal" hidden="1">Data!$A$1</definedName></definedNames><calcPr calcId="191029"/></workbook>`,
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/>`),
            'xl/worksheets/sheet1.xml': `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData>${rows}</sheetData></worksheet>`
        }
    })
}

function formulaSheet(formula) {
    return `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData><row r="1"><c r="A1"><f>${formula}</f></c></row></sheetData></worksheet>`
}

function relativeRuleTemplate() {
    const first = `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData><row r="5">${inline('A5', '{{a.x}}')}</row></sheetData><conditionalFormatting sqref="A1:A3"><cfRule type="expression" priority="1"><formula>Second!B6&gt;1</formula></cfRule></conditionalFormatting></worksheet>`
    const second = `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData><row r="5">${inline('A5', '{{b.y}}')}</row><row r="6"><c r="B6"><v>1</v></c></row></sheetData></worksheet>`
    return buildPackage({
        overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET, 'xl/worksheets/sheet2.xml': WORKSHEET },
        parts: {
            'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="First" sheetId="1" r:id="rId1"/><sheet name="Second" sheetId="2" r:id="rId2"/></sheets></workbook>`,
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${REL_NS}/worksheet" Target="worksheets/sheet2.xml"/>`),
            'xl/worksheets/sheet1.xml': first,
            'xl/worksheets/sheet2.xml': second
        }
    })
}

function oneSheetTemplate(rows, { sheetName = 'Data', tail = '', sheetRels = '' } = {}) {
    const parts = {
        'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="${sheetName}" sheetId="1" r:id="rId1"/></sheets></workbook>`,
        'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/>`),
        'xl/worksheets/sheet1.xml': `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"${sheetRels === '' ? '' : ` xmlns:r="${REL_NS}"`}><sheetData>${rows}</sheetData>${tail}</worksheet>`
    }
    if (sheetRels !== '') parts['xl/worksheets/_rels/sheet1.xml.rels'] = rels(sheetRels)
    return buildPackage({ overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET }, parts })
}

function notValidUTF8Name() {
    const placeholder = 'xl/aXY'
    const source = Buffer.from(zipSync({
        '[Content_Types].xml': strToU8('<Types/>'),
        [placeholder]: strToU8('x')
    }, { mtime: 315532800000 + 86400000 }))
    const wanted = Buffer.from([0x78, 0x6c, 0x2f, 0x61, 0xe2, 0x82])
    const marker = Buffer.from(placeholder)
    let from = 0
    for (;;) {
        const at = source.indexOf(marker, from)
        if (at < 0) break
        wanted.copy(source, at)
        from = at + marker.length
    }
    return source
}

function sheetPackage(sheets) {
    let entries = ''
    let relations = ''
    const parts = {}
    const overrides = {}
    for (let index = 0; index < sheets.length; index++) {
        const number = index + 1
        entries += `<sheet name="S${number}" sheetId="${number}" r:id="rId${number}"/>`
        relations += `<Relationship Id="rId${number}" Type="${REL_NS}/worksheet" Target="worksheets/sheet${number}.xml"/>`
        const name = `xl/worksheets/sheet${number}.xml`
        parts[name] = `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheetData>${sheets[index]}</sheetData></worksheet>`
        overrides[name] = WORKSHEET
    }
    parts['xl/workbook.xml'] = `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets>${entries}</sheets><calcPr calcId="1"/></workbook>`
    parts['xl/_rels/workbook.xml.rels'] = rels(relations)
    return buildPackage({ overrides, parts })
}

function editedPackage(source, edits) {
    const files = unzipSync(source)
    for (const [part, pairs] of Object.entries(edits)) {
        let text = strFromU8(files[part])
        for (const [from, to] of pairs) text = text.split(from).join(to)
        files[part] = strToU8(text)
    }
    return Buffer.from(zipSync(files, { mtime: 315532800000 + 86400000 }))
}

function sharedBudgetSheet(withMarker) {
    const children = 500
    let master = 'A1'
    for (let index = 2; index <= 500; index++) master += `+A${index}`
    let rows = `<row r="1"><c r="B1"><f t="shared" ref="B1:B${children + 1}" si="0">${master}</f></c></row>`
    for (let row = 2; row <= children + 1; row++) rows += `<row r="${row}"><c r="B${row}"><f t="shared" si="0"/></c></row>`
    if (withMarker) rows += `<row r="${children + 5}">${inline(`A${children + 5}`, '{{x}}')}</row>`
    return rows
}

function whitespaceKeyTemplate() {
    const row = `<row r="5"><c r="A5" t="s"><v>1</v></c><c r="B5" t="s"><v>0</v></c><c r="C5" t="str"><v>{{ b }}</v></c>`
        + `${inline('D5', '{{\u3000c}}')}${inline('E5', '{{item}}')}<c r="F5" t="str"><v>{{p q}}</v></c>${inline('G5', '{{\u00a0d}}')}${inline('H5', '{{ }}')}</row>`
    return buildPackage({
        overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET, 'xl/sharedStrings.xml': `${CT}.spreadsheetml.sharedStrings+xml` },
        parts: {
            'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${REL_NS}/sharedStrings" Target="sharedStrings.xml"/>`),
            'xl/sharedStrings.xml': `<?xml version="1.0"?><sst xmlns="${MAIN_NS}" count="2" uniqueCount="2"><si><t>{{ a }}</t></si><si><t>{{first name}}</t></si></sst>`,
            'xl/worksheets/sheet1.xml': `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData>${row}</sheetData></worksheet>`
        }
    })
}

const summaryRows = `<row r="1">${inline('A1', 'Report')}</row><row r="2">${inline('A2', 'Just text')}</row>`

const dateRows = ['2024-03-05T00:00:00.000Z', '2024-03-06T06:30:00.000Z', '2024-03-07T00:00:00.000Z']

function rowFor(key, index, dates) {
    const lower = key.toLowerCase()
    if (lower === 'date') return dates ? { $date: dateRows[(index - 1) % dateRows.length] } : 45000 + index
    if (lower === 'qty' || lower === 'amount') return index
    if (lower === 'price') return 2.5
    return `${lower}-${index}`
}

function objectsFor(keys, count, dates) {
    const objects = []
    for (let index = 1; index <= count; index++) {
        const object = {}
        for (const key of keys) object[key] = rowFor(key, index, dates)
        objects.push(object)
    }
    return objects
}

function revive(value) {
    if (Array.isArray(value)) return value.map(revive)
    if (value !== null && typeof value === 'object') {
        if (typeof value.$date === 'string') return new Date(value.$date)
        const copy = {}
        for (const [key, item] of Object.entries(value)) copy[key] = revive(item)
        return copy
    }
    return value
}

const fixtureNames = ['basic', 'chart', 'cfdv', 'names']

const scenarios = []

function scenario(name, input, options) {
    scenarios.push({ name, input, ...options })
}

for (const name of fixtureNames) {
    const counts = name === 'basic' ? [0, 1, 3, 1000] : [0, 3]
    for (const count of counts) {
        scenario(`${name}-r${count}`, readFileSync(join(fixtureFolder, `${name}.xlsx`)), { fixture: name, open: {}, values: { customer: 'Acme' }, rows: { default: count }, description: `The ${name} fixture of the npm package with ${count} rows.` })
    }
}
for (const count of [0, 1, 3]) {
    scenario(`table-r${count}`, readFileSync(join(fixtureFolder, 'table.xlsx')), { fixture: 'table', open: { area: { table: 'Sales' } }, values: { customer: 'Acme' }, rows: { default: count }, writeKeys: ['date', 'item', 'qty', 'price'], description: `The table fixture of the npm package, filled as the table Sales, with ${count} rows. The objects use lower case keys and leave out the formula column.` })
}
scenario('date-utc-r3', readFileSync(join(fixtureFolder, 'basic.xlsx')), { fixture: 'basic', open: {}, values: { customer: { $date: '2024-03-05T00:00:00.000Z' } }, rows: { default: 3 }, writeKeys: ['date', 'item', 'qty', 'price'], dates: true, writerOptions: { dateTimeZone: 'utc' }, description: 'Date values with dateTimeZone utc, in the objects and in a single value.' })
for (const count of [0, 1, 3]) {
    scenario(`full-r${count}`, fullTemplate(), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: { customer: 'PT Maju' }, rows: { default: count }, description: `A template with a table, a chart, merges, validations, names and a second sheet. Single values. ${count} rows.` })
}
for (const count of [0, 3]) {
    scenario(`two-areas-r${count}`, twoAreaTemplate(), { open: {}, values: {}, rows: { sales: count, costs: count }, description: `Two areas on one sheet and a hidden name for a total above them. ${count} rows in each.` })
}
scenario('two-areas-r1000', twoAreaTemplate(), { open: {}, values: {}, rows: { sales: 1000, costs: 3 }, description: 'Two areas, 1000 rows in the first.' })
scenario('two-areas-wrong-order', twoAreaTemplate(), { open: {}, values: {}, rows: { costs: 1, sales: 1 }, description: 'The second area is written first.' })
scenario('marker-whitespace', whitespaceKeyTemplate(), { open: {}, values: {}, rows: { default: 2 }, description: 'Keys with white space at an end are not markers, through shared strings, text results and inline strings.' })
const keyRows = `<row r="5">${inline('A5', '{{item}}')}${inline('B5', '{{qty}}')}</row>`
const cjk = '\u6f22'
scenario('cjk-sheet-name', oneSheetTemplate(keyRows, { sheetName: cjk.repeat(400) }), { open: {}, values: {}, rows: { default: 2 }, description: 'A sheet name of 400 CJK characters (1200 bytes in UTF-8).' })
scenario('cjk-hyperlink-target', oneSheetTemplate(keyRows, { tail: '<hyperlinks><hyperlink ref="A1" r:id="rId1"/></hyperlinks>', sheetRels: `<Relationship Id="rId1" Type="${REL_NS}/hyperlink" Target="${cjk.repeat(1500)}" TargetMode="External"/>` }), { open: {}, values: {}, rows: { default: 2 }, description: 'A hyperlink target of 1500 CJK characters (4500 bytes in UTF-8).' })
scenario('error-active-content-cid-cjk', fullTemplate({ extraParts: { 'xl/charts/_rels/chart1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/image" Target="cid:${cjk.repeat(1400)}" TargetMode="External"/>`) } }), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: {}, description: 'An image target of cid: and 1400 CJK characters is longer than 1024 units, so it is not a content-ID picture.' })
scenario('error-no-area', oneSheetTemplate(summaryRows), { open: {}, values: {}, rows: {}, description: 'A sheet without a key cell.' })
scenario('error-table-not-found', fullTemplate(), { open: { area: { table: 'Nope' } }, values: {}, rows: {}, description: 'The area names a table that does not exist.' })
scenario('error-bad-area', twoAreaTemplate(), { open: {}, values: {}, rows: { sales: 1 }, unnamedWrite: true, description: 'A template with two areas gets a write without an area name.' })
scenario('error-missing-value', fullTemplate(), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: { default: 1 }, description: 'A single value has no value in createWriter.' })
scenario('error-unknown-keys', fullTemplate(), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: { customer: 'x' }, rows: { default: 1 }, extraKey: 'bogus', description: 'An object has no key that the area has.' })
scenario('error-active-content', fullTemplate({ extraParts: { 'xl/charts/_rels/chart1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/oleObject" Target="https://example.com/a.xlsx" TargetMode="External"/>`) } }), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: {}, description: 'A chart with an external link.' })
scenario('error-active-content-cut-in-pair', fullTemplate({ extraParts: { 'xl/charts/_rels/chart1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/oleLink" Target="https://example.com/${'a'.repeat(59)}\u{1F600}tail" TargetMode="External"/>`) } }), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: {}, description: 'An external link target whose 80-unit cut falls inside a surrogate pair.' })
scenario('error-macros', fullTemplate({ mainType: `${CT}.spreadsheetml.sheet.macroEnabled.main+xml` }), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: {}, description: 'A macro-enabled main part.' })
scenario('error-value-before-formula', fullTemplate({ sheet1Rows: `<row r="4">${inline('A4', 'Date')}</row><row r="5">${inline('A5', '{{date}}')}<c r="D5"><v>1</v><f>C5*2</f></c></row>` }), { open: { area: { sheet: 'Data', cell: 'A5' } }, values: {}, rows: { default: 1 }, description: 'A cell has a value before its formula.' })
const fullArea = { area: { sheet: 'Data', cell: 'A5' } }
scenario('error-three-d-reference', fullTemplate({ sheet2: formulaSheet('SUM(Data:Summary!A1:A9)') }), { open: fullArea, values: {}, rows: {}, description: 'A formula of another sheet has a 3-D reference that includes the sheet of the area.' })
scenario('error-relative-rule-later-sheet', relativeRuleTemplate(), { open: {}, values: {}, rows: {}, description: 'A conditional format has a relative reference to an area on a later sheet.' })
scenario('error-relative-below-area', fullTemplate({ sheet1Rows: `<row r="4">${inline('A4', 'Date')}</row><row r="5">${inline('A5', '{{date}}')}<c r="D5"><f>B9</f></c></row><row r="9"><c r="B9"><v>1</v></c></row>` }), { open: fullArea, values: {}, rows: {}, description: 'A formula in the area row has a relative reference to a row below the area.' })
scenario('error-formula-too-long-after-move', fullTemplate({ sheet2: formulaSheet(`${'Data!A9+'.repeat(1023)}Data!A9`) }), { open: fullArea, values: {}, rows: {}, description: 'A formula of 8191 characters is longer than 8192 after the references move.' })
scenario('error-name-not-valid-utf8', notValidUTF8Name(), { open: {}, values: {}, rows: {}, description: 'A zip entry name that is not valid UTF-8.' })

const keepRows = `<row r="5">${inline('A5', '{{a}}')}${inline('B5', '{{b}}')}<c r="C5"><f>A5*2</f></c></row>`
const keepCells = `<row r="5">${inline('A5', '{{a}}')}${inline('B5', 'KEEP')}<c r="C5"><f>A5*2</f></c></row>`
const dataArea = { area: { sheet: 'Data', cell: 'A5' } }
scenario('empty-string-keeps-write-rows', oneSheetTemplate(keepCells), { open: dataArea, values: {}, writes: [{ area: null, kind: 'rows', rows: [[{ value: 1 }, { value: '' }, { value: '' }], [{ value: 2 }, { value: null }, { value: null }]] }], description: 'An empty string and null keep the template cell and its formula in writeRows.' })
scenario('empty-string-keeps-write-objects', oneSheetTemplate(keepRows), { open: {}, values: {}, writes: [{ area: null, kind: 'objects', objects: [{ a: 1, b: '' }, { a: 2, b: null }, { a: 3 }] }], description: 'An empty string and null keep the template cell in writeObjects.' })
scenario('empty-string-with-formula-or-link', oneSheetTemplate(`<row r="5">${inline('A5', '{{a}}')}${inline('B5', 'KEEP')}${inline('C5', 'KEEPC')}</row>`), { open: dataArea, values: {}, writes: [{ area: null, kind: 'rows', rows: [[{ value: 1 }, { value: '', formula: 'A5+1' }, { value: '', link: 'https://example.com' }]] }], description: 'An empty string with a formula or a link is a real cell, not a keep.' })
const belowRows = `<row r="5">${inline('A5', '{{a}}')}${inline('B5', '{{b}}')}</row><row r="9"><c r="A9"><v>1</v></c></row>`
const belowTail = `<conditionalFormatting sqref="A9:A9"><cfRule type="expression" dxfId="0" priority="1"><formula>$A$9&gt;0</formula></cfRule></conditionalFormatting><rowBreaks count="1" manualBreakCount="1"><brk id="9" max="16383" man="1"/></rowBreaks>`
const spannedRows = [[{ value: 'x', colspan: 2 }], [{ value: 'y', colspan: 2 }], [{ value: 'z', colspan: 2 }]]
const plainRows = [[{ value: 'x' }, { value: 'x2' }], [{ value: 'y' }, { value: 'y2' }], [{ value: 'z' }, { value: 'z2' }]]
scenario('tail-after-added-merges', oneSheetTemplate(belowRows, { tail: belowTail }), { open: dataArea, values: {}, writes: [{ area: null, kind: 'rows', rows: spannedRows }], description: 'Rows with colspan 2 add merges to a sheet without mergeCells. A conditionalFormatting and a rowBreaks below the area move after the new mergeCells.' })
scenario('tail-without-merges', oneSheetTemplate(belowRows, { tail: belowTail }), { open: dataArea, values: {}, writes: [{ area: null, kind: 'rows', rows: plainRows }], description: 'The same template and tail with rows that add no merges.' })
const areaRow = `<row r="5">${inline('A5', '{{a}}')}</row>`
scenario('shared-formula-budget-one-sheet', sheetPackage([sharedBudgetSheet(true)]), { open: { maxUncompressedBytes: 2000000 }, values: {}, rows: { default: 1 }, description: 'One sheet with 500 shared formulas of 500 references stays under a limit of 2,000,000 characters.' })
scenario('error-shared-formula-budget-three-sheets', sheetPackage([sharedBudgetSheet(true), sharedBudgetSheet(false), sharedBudgetSheet(false)]), { open: { maxUncompressedBytes: 2000000 }, values: {}, rows: {}, description: 'Three sheets share one budget of expanded shared formula text.' })
scenario('error-bad-row-number-in-fill', sheetPackage([areaRow, `<row r="1"><c r="A1"><f>S1!A6</f></c></row><row r="1.5"><c r="A2"><v>1</v></c></row>`]), { open: {}, values: {}, rows: { default: 2 }, description: 'A sheet that the fill rewrites has a row number that is not a whole number.' })
scenario('error-bad-row-number-zero-in-fill', sheetPackage([areaRow, `<row r="1"><c r="A1"><f>S1!A6</f></c></row><row r="0"><c r="A2"><v>1</v></c></row>`]), { open: {}, values: {}, rows: { default: 2 }, description: 'A sheet that the fill rewrites has the row number 0.' })
scenario('error-bad-row-number-no-r-past-last', sheetPackage([areaRow, `<row r="1"><c r="A1"><f>S1!A6</f></c></row><row r="1048576"><c r="A1048576"><v>1</v></c></row><row><c><v>2</v></c></row>`]), { open: {}, values: {}, rows: { default: 2 }, description: 'A row without r after row 1,048,576 in a sheet without an area.' })
scenario('error-bad-shared-index', sheetPackage([`${areaRow}<row r="9"><c r="B9"><f t="shared" ref="B9:B10" si="1.5">A9*2</f></c></row>`]), { open: {}, values: {}, rows: { default: 1 }, description: 'A shared formula index that is not a whole number.' })
scenario('error-bad-shared-index-negative', sheetPackage([`${areaRow}<row r="9"><c r="B9"><f t="shared" ref="B9:B10" si="-2">A9*2</f></c></row>`]), { open: {}, values: {}, rows: { default: 1 }, description: 'A negative shared formula index.' })
scenario('shared-formula-without-index', sheetPackage([`${areaRow}<row r="9"><c r="B9"><f t="shared" ref="B9:B10">A9*2</f></c></row>`]), { open: {}, values: {}, rows: { default: 1 }, description: 'A shared formula without an index stays legal.' })
scenario('error-marker-outside-row', sheetPackage([`${inline('A1', '{{a}}')}<row r="5">${inline('A5', '{{b}}')}</row>`]), { open: {}, values: {}, rows: {}, description: 'A cell with a marker before any row.' })
scenario('error-marker-after-self-closing-row', sheetPackage([`<row r="1"/>${inline('A1', '{{a}}')}`]), { open: {}, values: {}, rows: {}, description: 'A cell with a marker after a self-closing row.' })
scenario('marker-plain-cell-outside-row-opens', sheetPackage([`<c r="A1"><v>1</v></c><row r="5">${inline('A5', '{{a}}')}</row>`]), { open: {}, values: {}, rows: { default: 1 }, description: 'A plain cell outside a row does not stop the open.' })
for (const [label, header, totals] of [['huge-header', '9223372036854774784', '0'], ['header-past-sheet', '1048577', '0'], ['totals-past-sheet', '1', '1048577'], ['fraction', '1.5', '0'], ['text', 'many', '0'], ['negative', '-4', '0']]) {
    scenario(`error-table-row-count-${label}`, editedPackage(fullTemplate(), { 'xl/tables/table1.xml': [['ref="A4:C5"', `ref="A2000:C2001" headerRowCount="${header}" totalsRowCount="${totals}"`]] }), { open: { area: { table: 'Sales' } }, values: {}, rows: {}, description: `The table Sales has headerRowCount ${header} and totalsRowCount ${totals}.` })
}
scenario('table-row-counts-inside-sheet', editedPackage(fullTemplate(), { 'xl/tables/table1.xml': [['ref="A4:C5"', 'ref="A2000:C2003" headerRowCount="2" totalsRowCount="1"']] }), { open: { area: { table: 'Sales' } }, values: { customer: 'x', date: 'x', item: 'x', qty: 'x' }, rows: {}, description: 'Row counts inside the sheet keep the table area.' })
scenario('bad-table-not-the-area-opens', editedPackage(fullTemplate(), { 'xl/tables/table1.xml': [['ref="A4:C5"', 'ref="A4:C5" headerRowCount="x"']] }), { open: dataArea, values: { customer: 'x' }, rows: { default: 1 }, description: 'A bad table that is not the area does not stop the open.' })

function rawSheetPackage(sheetXml) {
    return buildPackage({
        overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET },
        parts: {
            'xl/workbook.xml': `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/>`),
            'xl/worksheets/sheet1.xml': sheetXml
        }
    })
}

const SHEET_OPEN = `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData>`
const MARKER_ROW = `<row r="1">${inline('A1', '{{m}}')}</row>`
const FUZZ_SHEET = '<0><sheetData></><row><c t="inlineStr"><is><t>{{m}}</t></></c></sheetData></>'
const mutatedSheetBytes = readFileSync(join(here, '..', 'testdata', 'template-xml', 'fuzz-mutated-sheet1.xml'))
const mutatedSheet = Buffer.from(mutatedSheetBytes.map(byte => (byte >= 0x80 || (byte < 0x20 && byte !== 9 && byte !== 10 && byte !== 13) ? 0x78 : byte))).toString('utf8')

const malformedScenarios = [
    ['fuzz-77-bytes', 'The 77-byte sheet of the first fuzz finding.', rawSheetPackage(FUZZ_SHEET)],
    ['fuzz-mutated-real-sheet', 'The mutated real worksheet of the second fuzz finding, in the full template.', fullTemplate({ extraParts: { 'xl/worksheets/sheet1.xml': mutatedSheet } })],
    ['empty-end-tag', 'An end tag with no name.', rawSheetPackage(`${SHEET_OPEN}<row r="1"><c t="inlineStr"><is><t>{{m}}</t></is></c></></row></sheetData></worksheet>`)],
    ['wrong-end-tag', 'An end tag that names another element.', rawSheetPackage(`${SHEET_OPEN}<row r="1"></c></row></sheetData></worksheet>`)],
    ['end-tag-wrong-case', 'An end tag with the wrong case.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetdata></worksheet>`)],
    ['element-name-digit', 'An element name that starts with a digit.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData><0/></worksheet>`)],
    ['attribute-name-digit', 'An attribute name that starts with a digit.', rawSheetPackage(`${SHEET_OPEN}<row 1r="1">${inline('A1', '{{m}}')}</row></sheetData></worksheet>`)],
    ['row-after-sheet-data', 'A row after the end of the sheet data.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData><row r="9"/></worksheet>`)],
    ['sheet-data-not-closed', 'The part ends inside the sheet data.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}`)],
    ['no-sheet-data-end', 'A worksheet without sheetData.', rawSheetPackage(`<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><dimension ref="A1"/></worksheet>`)],
    ['second-root', 'A second root element.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet><worksheet/>`)],
    ['text-after-root', 'Text after the root element.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet>text`)],
    ['text-before-root', 'Text before the root element.', rawSheetPackage(`text<worksheet xmlns="${MAIN_NS}"><sheetData>${MARKER_ROW}</sheetData></worksheet>`)],
    ['no-root', 'A part with a declaration and no root element.', rawSheetPackage('<?xml version="1.0"?>')]
]
for (const [label, description, input] of malformedScenarios) {
    scenario(`error-malformed-${label}`, input, { open: label === 'fuzz-mutated-real-sheet' ? fullArea : {}, values: {}, rows: {}, description })
}
const twiceRow = (rowAttributes, cellAttributes) => rawSheetPackage(`${SHEET_OPEN}<row ${rowAttributes}><c ${cellAttributes} t="inlineStr"><is><t>{{m}}</t></is></c></row></sheetData></worksheet>`)
const nineAttributes = Array.from({ length: 9 }, (_, index) => `a${index}="1"`).join(' ')
for (const [label, input] of [
    ['row-and-cell', twiceRow('r="2" r="2"', 'r="A2" r="A2"')],
    ['different-value', twiceRow('r="2" r="3"', 'r="A2"')],
    ['prefixed', twiceRow('r="2" x:y="1" x:y="2" xmlns:x="urn:x"', 'r="A2"')],
    ['after-nine-attributes', twiceRow(`${nineAttributes} a3="2"`, 'r="A2"')]
]) {
    scenario(`error-duplicate-attribute-${label}`, input, { open: {}, values: {}, rows: {}, description: 'An element has the same attribute twice.' })
}

const BYTES_TOKEN = 'BYTES@'
function patchBytes(source, part, bytes) {
    const files = unzipSync(source)
    const text = Buffer.from(files[part])
    const at = text.indexOf(BYTES_TOKEN)
    if (at < 0) throw new Error(`${part} has no token`)
    files[part] = new Uint8Array(Buffer.concat([text.subarray(0, at), Buffer.from(bytes), text.subarray(at + BYTES_TOKEN.length)]))
    return Buffer.from(zipSync(files, { mtime: 315532800000 + 86400000 }))
}
const sheetWithToken = (rowAttributes, text) => rawSheetPackage(`${SHEET_OPEN}<row r="1"${rowAttributes}>${inline('A1', '{{m}}')}${inline('B1', text)}</row></sheetData></worksheet>`)
const sharedWithToken = () => patchSource(whitespaceKeyTemplate())
function patchSource(source) {
    const files = unzipSync(source)
    files['xl/sharedStrings.xml'] = strToU8(strFromU8(files['xl/sharedStrings.xml']).replace('<t>{{ a }}</t>', `<t>${BYTES_TOKEN}</t>`))
    return Buffer.from(zipSync(files, { mtime: 315532800000 + 86400000 }))
}
const SHEET = 'xl/worksheets/sheet1.xml'
const utf8Cases = [
    ['sheet-attribute-name', 'The attribute name customHeight has bytes that are not UTF-8.', sheetWithToken(` ${BYTES_TOKEN}="1"`, 'x'), SHEET, [0x63, 0x75, 0x73, 0xcb, 0xb4, 0xa8, 0xff, 0xcb, 0x4e, 0x85, 0x74, 0x6f, 0x6d]],
    ['workbook-attribute-name', 'The attribute name sheetId in workbook.xml has bytes that are not UTF-8.', editedPackage(rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet>`), { 'xl/workbook.xml': [['sheetId', BYTES_TOKEN]] }), 'xl/workbook.xml', [0x73, 0x68, 0x65, 0x65, 0x74, 0x49, 0x64, 0x82, 0xd4, 0xb0, 0xde, 0x52]],
    ['text-in-shared-strings', 'A text node of the shared strings part has a byte 0xFF.', sharedWithToken(), 'xl/sharedStrings.xml', [0xff]],
    ['overlong-c0-af', 'An overlong form C0 AF in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0xc0, 0xaf]],
    ['surrogate-ed-a0-80', 'An encoded surrogate ED A0 80 in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0xed, 0xa0, 0x80]],
    ['above-10ffff-f4-90-80-80', 'A sequence above U+10FFFF in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0xf4, 0x90, 0x80, 0x80]],
    ['truncated-at-end', 'A truncated sequence at the end of the part.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet>${BYTES_TOKEN}`), SHEET, [0xe6, 0x97]],
    ['ff-before-control-character', 'A byte 0xFF before a control character: the first problem in byte order wins.', sheetWithToken('', `${BYTES_TOKEN}\u0001`), SHEET, [0xff]],
    ['wrong-end-tag-before-ff', 'A wrong end tag before a byte 0xFF.', rawSheetPackage(`${SHEET_OPEN}<row r="1"></c></row></sheetData></worksheet>${BYTES_TOKEN}`), SHEET, [0xff]]
]
function mutatedRealSheetWithBadBytes() {
    const files = unzipSync(fullTemplate())
    files['xl/worksheets/sheet1.xml'] = new Uint8Array(mutatedSheetBytes)
    return Buffer.from(zipSync(files, { mtime: 315532800000 + 86400000 }))
}
scenario('error-utf8-fuzz-mutated-real-sheet', mutatedRealSheetWithBadBytes(), { open: fullArea, values: {}, rows: {}, description: 'The mutated real worksheet of the second fuzz finding with its bad bytes: they come before the wrong end tag.' })
for (const [label, description, input, part, bytes] of utf8Cases) {
    scenario(`error-utf8-${label}`, patchBytes(input, part, bytes), { open: {}, values: {}, rows: {}, description })
}
const xmlCharCases = [
    ['sheet-namespace-value', 'A namespace value with the control characters 00 01 00 00.', rawSheetPackage(`<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/rel${BYTES_TOKEN}nships"><sheetData>${MARKER_ROW}</sheetData></worksheet>`), SHEET, [0x00, 0x01, 0x00, 0x00]],
    ['text-in-shared-strings', 'A text node of the shared strings part has the control character 0x01.', sharedWithToken(), 'xl/sharedStrings.xml', [0x01]],
    ['vertical-tab', 'A vertical tab in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0x0b]],
    ['fffe', 'The character U+FFFE in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0xef, 0xbf, 0xbe]],
    ['ffff', 'The character U+FFFF in a text node.', sheetWithToken('', BYTES_TOKEN), SHEET, [0xef, 0xbf, 0xbf]],
    ['before-wrong-end-tag', 'A control character before a wrong end tag.', rawSheetPackage(`${SHEET_OPEN}<row r="1">${BYTES_TOKEN}</c></row></sheetData></worksheet>`), SHEET, [0x01]]
]
for (const [label, description, input, part, bytes] of xmlCharCases) {
    scenario(`error-xmlchar-${label}`, patchBytes(input, part, bytes), { open: {}, values: {}, rows: {}, description })
}
scenario('utf8-four-byte-character-fills', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW.replace('</row>', `${inline('B1', '\u{1F600} \u00e9 \u65e5\u672c')}</row>`)}</sheetData></worksheet>`), { open: {}, values: {}, rows: { default: 2 }, description: 'A text node with a 4-byte character, an accent and CJK characters opens and fills.' })
scenario('xml-white-space-and-c1-characters-fill', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW.replace('</row>', `${inline('B1', 'a\tb\u0085c\u007fd')}</row>`)}</sheetData></worksheet>`), { open: {}, values: {}, rows: { default: 2 }, description: 'A tab, U+0085 and U+007F are allowed.' })

const nameRow = inside => rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}${inside}</sheetData></worksheet>`)
const nameCases = [
    ['element-two-colons', 'An element name with two colons.', nameRow('<x:a:b/>')],
    ['element-colon-first', 'An element name that starts with a colon.', nameRow('<:row/>')],
    ['element-colon-last', 'An element name that ends with a colon.', nameRow('<row:/>')],
    ['element-double-colon', 'An element name with a double colon.', nameRow('<a::b/>')],
    ['attribute-colon-last', 'An attribute name that ends with a colon.', nameRow('<row r="2" a:="1"/>')],
    ['attribute-colon-first', 'An attribute name that starts with a colon.', nameRow('<row r="2" :a="1"/>')],
    ['attribute-two-colons', 'An attribute name with two colons.', nameRow('<row r="2" xmlns:r="urn:r" r:id:="1"/>')],
    ['declaration-empty-prefix', 'A namespace declaration with an empty prefix name.', nameRow('<row r="2" xmlns:="u"/>')],
    ['end-tag-colon-last', 'An end tag name that ends with a colon: an end tag must equal the open element name, so the end tag text applies.', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</x:sheetData:></worksheet>`)],
    ['workbook-attribute-r-id-colon', 'The fuzz finding: the attribute r:id: in workbook.xml.', editedPackage(rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet>`), { 'xl/workbook.xml': [['r:id="rId1"', 'r:id:="rId1"']] })]
]
for (const [label, description, input] of nameCases) {
    scenario(`error-qname-${label}`, input, { open: {}, values: {}, rows: {}, description })
}
const unboundCases = [
    ['element', 'An element with a prefix that has no binding.', nameRow('<q:foo/>')],
    ['attribute', 'An attribute with a prefix that has no binding.', nameRow('<row r="2" q:attr="1"/>')],
    ['closed-sibling', 'The binding is on a sibling that is closed.', nameRow('<row r="2" xmlns:q="urn:q"/><row r="3"><q:c/></row>')],
    ['other-prefix', 'Another prefix has a binding.', nameRow('<row r="2" xmlns:p="urn:p"><q:c/></row>')],
    ['root-no-binding', 'The worksheet root has a prefix and no binding at all.', rawSheetPackage(`<?xml version="1.0"?><x:worksheet><x:sheetData>${MARKER_ROW}</x:sheetData></x:worksheet>`)],
    ['workbook-attribute', 'An attribute of workbook.xml has a prefix that has no binding.', editedPackage(rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData></worksheet>`), { 'xl/workbook.xml': [['sheetId="1"', 'q:sheetId="1"']] })]
]
for (const [label, description, input] of unboundCases) {
    scenario(`error-unbound-prefix-${label}`, input, { open: {}, values: {}, rows: {}, description })
}
scenario('qname-and-prefix-controls-fill', rawSheetPackage(`<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:mc="urn:mc" mc:Ignorable="x"><sheetData>${MARKER_ROW}<row r="2" xmlns:\u00e9="urn:e" \u00e9:\u00e9="1"><c r="A2" t="inlineStr"><is><t xml:space="preserve">a</t></is></c></row><row r="3" q:z="1" xmlns:q="urn:q"/></sheetData></worksheet>`), { open: {}, values: {}, rows: { default: 2 }, description: 'Names with one colon, the xml prefix, mc:Ignorable, characters above 0x7F on both sides of a colon and a declaration after its use pass.' })

const XDR_NS = 'http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing'
const controlAnchor = '<anchor moveWithCells="1"><from><xdr:col>1</xdr:col><xdr:colOff>38100</xdr:colOff><xdr:row>2</xdr:row><xdr:rowOff>0</xdr:rowOff></from><to><xdr:col>3</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>4</xdr:row><xdr:rowOff>0</xdr:rowOff></to></anchor>'
const controlSheet = tail => `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:r="${REL_NS}" xmlns:xdr="${XDR_NS}" xmlns:x14="http://schemas.microsoft.com/office/spreadsheetml/2009/9/main" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><sheetData><row r="5">${inline('A5', '{{date}}')}${inline('B5', '{{item}}')}</row>${tail}</worksheet>`
for (const [label, description, tail, active] of [
    ['control-anchor-active-content', 'A form control with an xdr:row in its anchor, in a package with an ActiveX part: the active content error, not a row after the sheet data.', `</sheetData><controls><mc:AlternateContent><mc:Choice Requires="x14"><control shapeId="1025" r:id="rId3" name="Button 1"><controlPr defaultSize="0" print="0">${controlAnchor}</controlPr></control></mc:Choice></mc:AlternateContent></controls>`, true],
    ['ole-anchor-active-content', 'An OLE object with an xdr:row in its anchor, in a package with an ActiveX part.', `</sheetData><oleObjects><mc:AlternateContent><mc:Choice Requires="x14"><oleObject progId="x" shapeId="1"><objectPr>${controlAnchor}</objectPr></oleObject></mc:Choice></mc:AlternateContent></oleObjects>`, true],
    ['control-anchor-unsupported', 'A form control with an xdr:row in its anchor on the area sheet.', `</sheetData><controls><mc:AlternateContent><mc:Choice Requires="x14"><control shapeId="1025" name="Button 1"><controlPr defaultSize="0">${controlAnchor}</controlPr></control></mc:Choice></mc:AlternateContent></controls>`, false],
    ['main-row-after-sheet-data', 'A row of the main namespace after the sheet data.', '</sheetData><row r="9"/>', false],
    ['prefixed-main-row-after-sheet-data', 'A prefixed row of the main namespace after the sheet data.', `</sheetData><x:row xmlns:x="${MAIN_NS}" r="9"/>`, false]
]) {
    const parts = { 'xl/worksheets/sheet1.xml': controlSheet(tail) }
    if (active) parts['xl/activeX/activeX1.xml'] = '<?xml version="1.0"?><ocx/>'
    scenario(`error-${label}`, fullTemplate({ extraParts: parts }), { open: fullArea, values: {}, rows: {}, description })
}
scenario('other-namespace-row-after-sheet-data-opens', rawSheetPackage(`${SHEET_OPEN}${MARKER_ROW}</sheetData><row xmlns="urn:other" r="9"/></worksheet>`), { open: {}, values: {}, rows: { default: 2 }, description: 'A row of another namespace after the sheet data is not a sheet row.' })

const ncnameCases = [
    ['element-digit', 'The local name of an element starts with a digit after the colon.', nameRow('<q:1b xmlns:q="urn:q"/>')],
    ['attribute-digit', 'The local name of an attribute starts with a digit after the colon.', nameRow('<row r="2" xmlns:q="urn:q" q:1b="1"/>')],
    ['element-hyphen', 'The local name of an element starts with a hyphen after the colon.', nameRow('<q:-b xmlns:q="urn:q"/>')],
    ['attribute-dot', 'The local name of an attribute starts with a dot after the colon.', nameRow('<row r="2" xmlns:q="urn:q" q:.b="1"/>')],
    ['end-tag-digit', 'An end tag with a digit after the colon: the end tag text applies.', nameRow('<q:a xmlns:q="u"></q:1a>')],
    ['element-colon-only', 'An element name with nothing after the colon.', nameRow('<q:/>')],
    ['double-colon', 'An attribute name with a double colon.', nameRow('<row r="2" xmlns:q="urn:q" q::b="1"/>')],
    ['after-70kb', 'The bad name comes after 70 KB of content.', nameRow(`<row r="2">${inline('A2', 'x'.repeat(70000))}</row><q:1b xmlns:q="urn:q"/>`)]
]
for (const [label, description, input] of ncnameCases) {
    scenario(`error-ncname-${label}`, input, { open: {}, values: {}, rows: {}, description })
}
scenario('ncname-q1-b-fills', nameRow('<q1:b xmlns:q1="urn:q1" q1:c-1.d="1"/>'), { open: {}, values: {}, rows: { default: 2 }, description: 'A prefix with a digit, and a local name with a hyphen, a dot and a digit after its first character, pass.' })
scenario('ncname-non-ascii-and-underscore-fills', nameRow('<q:\u00e9 xmlns:q="urn:q" q:_b="1"/>'), { open: {}, values: {}, rows: { default: 2 }, description: 'A local name that starts with a non-ASCII letter or an underscore passes.' })

function nestedNamespacePackage(depth, declarations) {
    let declared = ''
    for (let index = 0; index < declarations; index++) declared += ` xmlns:p${index}="urn:z"`
    return rawSheetPackage(`<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData>${MARKER_ROW}</sheetData>${`<extLst${declared}>`.repeat(depth)}${'</extLst>'.repeat(depth)}</worksheet>`)
}
scenario('error-namespace-limit-one-element', nestedNamespacePackage(1, 1025), { open: {}, values: {}, rows: {}, description: 'One element has 1,025 namespace declarations.' })
scenario('error-namespace-limit-in-scope', nestedNamespacePackage(11, 100), { open: {}, values: {}, rows: {}, description: 'Eleven nested elements have 100 namespace declarations each, 1,100 in scope.' })
scenario('namespace-limit-edge-one-element', nestedNamespacePackage(1, 1023), { open: {}, values: {}, rows: { default: 1 }, description: 'One element has 1,023 namespace declarations. With the default namespace of the root it is 1,024 in scope.' })
scenario('namespace-limit-edge-in-scope', nestedNamespacePackage(10, 102), { open: {}, values: {}, rows: { default: 1 }, description: 'Ten nested elements have 102 namespace declarations each.' })

const PREFIX_ROWS = `<row r="1"><c r="A1"><f>SUM(B5:B5)</f></c></row>`
    + `<row r="2">${inline('A2', 'Report')}</row>`
    + `<row r="5">${inline('A5', '{{date}}', 1)}${inline('B5', '{{amount}}')}<c r="E5"><f>B5*2</f></c></row>`
    + `<row r="6">${inline('A6', 'Total')}<c r="B6"><f>SUM(B5:B5)</f></c></row>`
const PREFIX_TAIL = `<mergeCells count="1"><mergeCell ref="C5:D5"/></mergeCells>`
    + `<conditionalFormatting sqref="B5:B6"><cfRule type="expression" dxfId="0" priority="1"><formula>$B5&gt;$B$6</formula></cfRule></conditionalFormatting>`
    + `<hyperlinks><hyperlink ref="A2" location="Data!A6"/></hyperlinks>`
const PREFIX_WORKBOOK = `<workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets><calcPr calcId="191029"/></workbook>`
const XML_DECLARATION = '<?xml version="1.0"?>'

function prefixedPart(text, prefix = 'x') {
    return XML_DECLARATION + text.substring(XML_DECLARATION.length).replace(/<(\/?)([A-Za-z_])/g, `<$1${prefix}:$2`).replace(`xmlns="${MAIN_NS}"`, `xmlns:${prefix}="${MAIN_NS}"`)
}

function prefixTemplate(editSheet = text => text, tail = PREFIX_TAIL) {
    const plainSheet = `${XML_DECLARATION}<worksheet xmlns="${MAIN_NS}"><sheetData>${PREFIX_ROWS}</sheetData>${tail}</worksheet>`
    return buildPackage({
        overrides: { 'xl/worksheets/sheet1.xml': WORKSHEET, 'xl/styles.xml': `${CT}.spreadsheetml.styles+xml` },
        parts: {
            'xl/workbook.xml': prefixedPart(XML_DECLARATION + PREFIX_WORKBOOK),
            'xl/_rels/workbook.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${REL_NS}/styles" Target="styles.xml"/>`),
            'xl/worksheets/sheet1.xml': editSheet(prefixedPart(plainSheet)),
            'xl/styles.xml': prefixedPart(STYLES)
        }
    })
}

const prefixWrites = { open: {}, values: {}, rows: { default: 3 }, writeKeys: ['date', 'amount'], dates: true, writerOptions: { dateTimeZone: 'utc' } }
const spanned = [[{ value: 'spanned', colspan: 2 }], [{ value: 'b', link: 'https://example.com' }, { value: 'c' }]]
const prefixedCases = [
    ['a-root-prefix', 'A template that uses the prefix x for all elements.', text => text],
    ['b-default-and-prefix', 'A root that binds the main namespace as the default and with the prefix x.', text => text.replace(`<x:worksheet xmlns:x="${MAIN_NS}">`, `<x:worksheet xmlns:x="${MAIN_NS}" xmlns="${MAIN_NS}">`)],
    ['c-sheet-data-rebinds', 'A sheetData element that binds the prefix y to the main namespace for its rows.', text => {
        const start = text.indexOf('<x:sheetData>')
        const end = text.indexOf('</x:sheetData>') + '</x:sheetData>'.length
        const inner = text.substring(start, end).replace(/<(\/?)x:/g, '<$1y:').replace('<y:sheetData>', `<y:sheetData xmlns:y="${MAIN_NS}">`)
        return text.substring(0, start) + inner + text.substring(end)
    }],
    ['d-two-prefixes', 'A root that binds the main namespace to the prefixes x and w, with w in the sheet data.', text => {
        const bound = text.replace(`<x:worksheet xmlns:x="${MAIN_NS}">`, `<x:worksheet xmlns:x="${MAIN_NS}" xmlns:w="${MAIN_NS}">`)
        const start = bound.indexOf('<x:sheetData>')
        const end = bound.indexOf('</x:sheetData>') + '</x:sheetData>'.length
        return bound.substring(0, start) + bound.substring(start, end).replace(/<(\/?)x:/g, '<$1w:') + bound.substring(end)
    }]
]
for (const [label, description, edit] of prefixedCases) {
    scenario(`prefix-${label}-objects`, prefixTemplate(edit), { ...prefixWrites, description: `${description} Objects.` })
    scenario(`prefix-${label}-merges`, prefixTemplate(edit), { open: {}, values: {}, writes: [{ area: null, kind: 'rows', rows: spanned }], description: `${description} Rows with a colspan and a link.` })
}
scenario('prefix-a-root-prefix-no-merge-cells', prefixTemplate(text => text, '<hyperlinks><hyperlink ref="A2" location="Data!A6"/></hyperlinks>'), { open: {}, values: {}, writes: [{ area: null, kind: 'rows', rows: spanned }], description: 'A prefixed template without mergeCells gets a mergeCells element with the prefix.' })
const noMergeTail = '<hyperlinks><hyperlink ref="A2" location="Data!A6"/></hyperlinks>'
for (const [label, declared, first] of [['x-first', 'xmlns:x', 'x'], ['y-first', 'xmlns:y', 'y']]) {
    const bindings = label === 'x-first' ? `xmlns:x="${MAIN_NS}" xmlns:y="${MAIN_NS}"` : `xmlns:y="${MAIN_NS}" xmlns:x="${MAIN_NS}"`
    scenario(`prefix-e-fallback-${label}-merges`, prefixTemplate(text => text
        .replace(`<x:worksheet xmlns:x="${MAIN_NS}">`, `<x:worksheet ${bindings}>`)
        .replace('<x:hyperlinks>', '<o:phoneticPr xmlns:o="urn:o"/><x:hyperlinks>'), noMergeTail),
    { open: {}, values: {}, writes: [{ area: null, kind: 'rows', rows: spanned }], description: `A root that binds the main namespace to x and y, with ${first} first. The mergeCells element goes before an element of another namespace, so it takes the first prefix that the root declared.` })
}
scenario('error-prefix-unbound-area-row', prefixTemplate(text => text.replace(`<x:worksheet xmlns:x="${MAIN_NS}">`, `<x:worksheet xmlns:x="${MAIN_NS}" xmlns:z="urn:other">`).replace('<x:row r="5">', '<x:row r="5" xmlns:x="urn:other">')), { open: {}, values: {}, rows: {}, description: 'The area row binds its prefix to another namespace, and no other prefix is bound to the main namespace.' })
scenario('error-prefix-unbound-worksheet', prefixTemplate(text => text.replace(`xmlns:x="${MAIN_NS}"`, 'xmlns:x="urn:other"')), { open: {}, values: {}, rows: {}, description: 'The worksheet prefix is not bound to the main namespace.' })

const strictSheet = (inside, declaration = '<?xml version="1.0"?>') => `${declaration}<worksheet xmlns="${MAIN_NS}"><sheetData>${MARKER_ROW}</sheetData>${inside}</worksheet>`
const slug = label => label.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
const refusedSlugs = new Set()
function strictScenario(group, label, sheet, accepted, description) {
    const name = `strict-${group}-${slug(label)}`
    if (refusedSlugs.has(name)) throw new Error(`${name} is twice`)
    refusedSlugs.add(name)
    scenario(name, rawSheetPackage(sheet), { open: {}, values: {}, rows: accepted ? { default: 1 } : {}, description })
}
for (const [label, inside] of REFUSED) strictScenario('refused', label, strictSheet(inside), false, `The strict scan refuses ${label}.`)
for (const [label, declaration] of DECLARATIONS) strictScenario('declaration', label, strictSheet('', declaration), false, `The strict scan refuses this XML declaration: ${label}.`)
for (const [label, inside] of ACCEPTED) strictScenario('accepted', label, strictSheet(inside), true, `The strict scan accepts ${label}.`)
for (const [label, declaration] of DECLARATIONS_ACCEPTED) strictScenario('declaration-accepted', label, strictSheet('', declaration), true, `The strict scan accepts this XML declaration: ${label}.`)
const acceptedOrder = new Set(['prefix-declared-after-use', 'nine-prefixed-attributes-different-names'])
for (const [label, inside] of ORDER) strictScenario('order', label, strictSheet(inside), acceptedOrder.has(label), `The first problem in byte order wins: ${label}.`)
const encodedMain = 'http://schemas.openxmlformats.org/spreadsheetml/2006/m&#x61;in'
const encodedSheet = `<?xml version="1.0"?><x:worksheet xmlns:x="${encodedMain}"><x:sheetData><x:row r="1"><x:c r="A1" t="inlineStr"><x:is><x:t>{{m}}</x:t></x:is></x:c></x:row></x:sheetData></x:worksheet>`
scenario('strict-decoded-main-namespace', rawSheetPackage(encodedSheet), { open: {}, values: {}, rows: { default: 2 }, description: 'The main namespace is declared with a reference. The scanner compares the decoded value.' })
scenario('strict-decoded-main-namespace-row-after-data', rawSheetPackage(encodedSheet.replace('</x:sheetData>', '</x:sheetData><x:row/>')), { open: {}, values: {}, rows: {}, description: 'A row after the sheet data, with the main namespace declared with a reference.' })

function damageEntry(buffer, name, { crc = false, size } = {}) {
    const result = Buffer.from(buffer)
    for (let offset = 0; offset + 46 <= result.length; offset++) {
        if (result.readUInt32LE(offset) !== 0x02014b50) continue
        const nameLength = result.readUInt16LE(offset + 28)
        if (result.toString('utf8', offset + 46, offset + 46 + nameLength) !== name) continue
        const local = result.readUInt32LE(offset + 42)
        if (crc) {
            const changed = (result.readUInt32LE(offset + 16) ^ 0x5a5a5a5a) >>> 0
            result.writeUInt32LE(changed, offset + 16)
            result.writeUInt32LE(changed, local + 14)
        }
        if (size !== undefined) {
            result.writeUInt32LE(size, offset + 24)
            result.writeUInt32LE(size, local + 22)
        }
        return result
    }
    throw new Error(`no entry ${name}`)
}

function damagedSheet(badRow) {
    let rows = MARKER_ROW
    if (badRow) rows += '<row r="99999999"><c r="A2"><v>1</v></c></row>'
    for (let index = 0; index < 8000; index++) rows += `<row r="${index + 3}"><c r="A${index + 3}"><v>${index}</v></c></row>`
    return `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}"><sheetData>${rows}</sheetData></worksheet>`
}
const SHEET_PART = 'xl/worksheets/sheet1.xml'
scenario('error-damage-bad-row-good-crc', rawSheetPackage(damagedSheet(true)), { open: {}, values: {}, rows: {}, description: 'A bad row in an entry with a good CRC-32 gives the error of the row.' })
scenario('error-damage-bad-row-bad-crc', damageEntry(rawSheetPackage(damagedSheet(true)), SHEET_PART, { crc: true }), { open: {}, values: {}, rows: {}, description: 'A bad row in an entry with a bad CRC-32 gives BAD_ZIP.' })
scenario('error-damage-bad-crc-only', damageEntry(rawSheetPackage(damagedSheet(false)), SHEET_PART, { crc: true }), { open: {}, values: {}, rows: {}, description: 'A bad CRC-32 and no other problem gives BAD_ZIP.' })
scenario('error-damage-bad-row-bad-crc-small-size', damageEntry(rawSheetPackage(damagedSheet(true)), SHEET_PART, { crc: true, size: 196608 }), { open: {}, values: {}, rows: {}, description: 'A size limit during the read of the rest keeps the error of the row.' })

function collect() {
    const chunks = []
    const stream = new Writable({ write(chunk, _encoding, callback) { chunks.push(Buffer.from(chunk)); callback() } })
    return { stream, buffer: () => Buffer.concat(chunks) }
}

function describeError(error, stage) {
    return { stage, class: error?.constructor?.name ?? 'Error', code: error?.code ?? null, message: String(error?.message ?? error) }
}

function listEntries(buffer) {
    let end = buffer.length - 22
    while (end >= 0 && buffer.readUInt32LE(end) !== 0x06054b50) end--
    const count = buffer.readUInt16LE(end + 10)
    let offset = buffer.readUInt32LE(end + 16)
    const entries = []
    for (let index = 0; index < count; index++) {
        const method = buffer.readUInt16LE(offset + 10)
        const crc = buffer.readUInt32LE(offset + 16)
        const compressedSize = buffer.readUInt32LE(offset + 20)
        const size = buffer.readUInt32LE(offset + 24)
        const nameLength = buffer.readUInt16LE(offset + 28)
        const extraLength = buffer.readUInt16LE(offset + 30)
        const commentLength = buffer.readUInt16LE(offset + 32)
        const headerOffset = buffer.readUInt32LE(offset + 42)
        const name = buffer.toString('utf8', offset + 46, offset + 46 + nameLength)
        const dataStart = headerOffset + 30 + buffer.readUInt16LE(headerOffset + 26) + buffer.readUInt16LE(headerOffset + 28)
        const sha256 = createHash('sha256').update(buffer.subarray(dataStart, dataStart + compressedSize)).digest('hex')
        entries.push({ name, method, crc32: crc, compressedSize, size, compressedSha256: sha256 })
        offset += 46 + nameLength + extraLength + commentLength
    }
    return entries
}

function writeJSON(path, value) {
    writeFileSync(path, JSON.stringify(value, null, 1) + '\n')
}

async function run(item) {
    const folder = join(root, item.name)
    mkdirSync(folder, { recursive: true })
    writeFileSync(join(folder, 'input.xlsx'), item.input)
    const caseInfo = { name: item.name, description: item.description, open: item.open, values: item.values, writes: [] }
    if (item.writerOptions !== undefined) caseInfo.writerOptions = item.writerOptions
    let template
    let outcome
    try {
        template = await openTemplate(item.input, item.open)
    } catch (error) {
        writeJSON(join(folder, 'case.json'), caseInfo)
        writeJSON(join(folder, 'error.json'), describeError(error, 'open'))
        return
    }
    const areas = template.areas
    const markers = template.markers
    const keysByName = new Map()
    for (const area of areas) keysByName.set(area.name, area.keys)
    if (areas.length === 0) {
        const byArea = new Map()
        for (const marker of markers) {
            if (marker.area === null) continue
            const key = marker.key.slice(marker.area.length + 1)
            if (!byArea.has(marker.area)) byArea.set(marker.area, [])
            byArea.get(marker.area).push(key)
        }
        for (const [name, keys] of byArea) keysByName.set(name, keys)
    }
    const names = Object.keys(item.rows ?? {})
    if (item.writes !== undefined) for (const write of item.writes) caseInfo.writes.push({ ...write, count: (write.rows ?? write.objects).length })
    for (const name of names) {
        const keys = item.writeKeys ?? keysByName.get(name) ?? keysByName.values().next().value ?? []
        const objects = objectsFor(keys, item.rows[name], item.dates === true)
        if (item.extraKey !== undefined && objects.length > 0) objects[0] = { [item.extraKey]: 1 }
        const unnamed = name === 'default' && areas.length <= 1 || item.unnamedWrite === true
        caseInfo.writes.push({ area: unnamed ? null : name, count: item.rows[name], objects })
    }
    writeJSON(join(folder, 'case.json'), caseInfo)
    const sink = collect()
    let writer
    try {
        writer = template.createWriter(sink.stream, { values: revive(item.values), ...item.writerOptions })
    } catch (error) {
        writeJSON(join(folder, 'error.json'), describeError(error, 'createWriter'))
        writeJSON(join(folder, 'open.json'), { areas, markers })
        await template.close()
        return
    }
    try {
        for (const write of caseInfo.writes) {
            const target = write.area === null ? writer : writer.area(write.area)
            if (write.kind === 'rows') await target.writeRows(write.rows.map(cells => ({ cells })))
            else await target.writeObjects(revive(write.objects))
        }
        outcome = await writer.end()
    } catch (error) {
        writeJSON(join(folder, 'error.json'), describeError(error, 'write'))
        writeJSON(join(folder, 'open.json'), { areas, markers })
        try { await writer.abort() } catch { }
        await template.close()
        return
    }
    await template.close()
    const output = sink.buffer()
    writeJSON(join(folder, 'open.json'), { areas, markers })
    writeJSON(join(folder, 'result.json'), outcome)
    writeJSON(join(folder, 'entries.json'), listEntries(output))
    const parts = unzipSync(output)
    for (const [name, bytes] of Object.entries(parts)) {
        if (name.endsWith('/')) continue
        const target = join(folder, 'parts', name)
        mkdirSync(dirname(target), { recursive: true })
        writeFileSync(target, bytes)
    }
}

rmSync(root, { recursive: true, force: true })
mkdirSync(root, { recursive: true })
for (const item of scenarios) await run(item)
console.log(`template: ${scenarios.length} cases`)
