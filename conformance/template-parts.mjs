import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { strToU8, unzipSync, zipSync } from 'fflate'
import { openTemplate } from '@faber-eng/xlsx-tools'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'conformance', 'template-parts')

const MAIN_NS = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL_NS = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PKG_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'
const CT = 'application/vnd.openxmlformats-officedocument'
const WORKSHEET = `${CT}.spreadsheetml.worksheet+xml`
const XDR_NS = 'http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing'
const CHART_NS = 'http://schemas.openxmlformats.org/drawingml/2006/chart'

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

function sheetRels(...pairs) {
    let xml = ''
    for (let index = 0; index < pairs.length; index++) xml += `<Relationship Id="rId${index + 1}" Type="${REL_NS}/${pairs[index][0]}" Target="${pairs[index][1]}"/>`
    return rels(xml)
}

function workbookXml(inner, sheetNames = ['Data']) {
    let sheets = ''
    for (let index = 0; index < sheetNames.length; index++) sheets += `<sheet name="${sheetNames[index]}" sheetId="${index + 1}" r:id="rId${index + 1}"/>`
    return `<?xml version="1.0"?><workbook xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheets>${sheets}</sheets>${inner}</workbook>`
}

function workbookRels(count, extra = '') {
    let xml = ''
    for (let index = 1; index <= count; index++) xml += `<Relationship Id="rId${index}" Type="${REL_NS}/worksheet" Target="worksheets/sheet${index}.xml"/>`
    return rels(xml + extra)
}

function worksheet(rows, tail = '') {
    return `<?xml version="1.0"?><worksheet xmlns="${MAIN_NS}" xmlns:r="${REL_NS}"><sheetData>${rows}</sheetData>${tail}</worksheet>`
}

const STYLES_PLAIN = `<?xml version="1.0"?><styleSheet xmlns="${MAIN_NS}"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="14" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"><alignment horizontal="center"/><protection locked="0"/></xf></cellXfs></styleSheet>`
const STYLES_CUSTOM = `<?xml version="1.0"?><styleSheet xmlns="${MAIN_NS}"><numFmts><numFmt numFmtId="170" formatCode="0.0&quot;x&quot;"/><numFmt numFmtId="171" formatCode="#,##0.00"/></numFmts><fonts count="1"><font><sz val="11"/></font></fonts><fills count="1"><fill><patternFill patternType="none"/></fill></fills><borders count="1"><border><left/></border></borders><cellXfs count="abc"><xf applyNumberFormat="0" xfId="0" numFmtId="170" fontId="0" fillId="0" borderId="0"/><xf numFmtId="171" fontId="0" fillId="0" borderId="0" applyAlignment="1"><alignment wrapText="1"/></xf><xf fontId="0" fillId="0" borderId="0" note="a &amp; b &quot;q&quot;"/></cellXfs></styleSheet>`

const dateRow = `<row r="4">${inline('A4', 'a')}${inline('B4', 'b')}${inline('C4', 'c')}</row>`
    + `<row r="5">${inline('A5', '{{d1}}', 0)}${inline('B5', '{{d2}}', 2)}${inline('C5', '{{d3}}', 0)}</row>`
    + `<row r="6"><c r="B6"><f>SUM(A5:A5)</f></c></row>`

function oneSheet({ workbook, styles, mainType, extraParts = {}, extraOverrides = {}, rows }) {
    const overrides = { 'xl/worksheets/sheet1.xml': WORKSHEET, ...extraOverrides }
    const parts = {
        'xl/workbook.xml': workbook ?? workbookXml('<calcPr calcId="1"/>'),
        'xl/_rels/workbook.xml.rels': workbookRels(1, styles === undefined ? '' : `<Relationship Id="rId9" Type="${REL_NS}/styles" Target="styles.xml"/>`),
        'xl/worksheets/sheet1.xml': worksheet(rows ?? `<row r="5">${inline('A5', '{{a}}')}${inline('B5', '{{b}}')}</row><row r="6"><c r="B6"><f>SUM(B5:B5)</f></c></row>`),
        ...extraParts
    }
    if (styles !== undefined) {
        parts['xl/styles.xml'] = styles
        overrides['xl/styles.xml'] = `${CT}.spreadsheetml.styles+xml`
    }
    return buildPackage({ parts, overrides, mainType })
}

function twoAreas(workbook) {
    const rows = `<row r="1"><c r="A1"><f>SUM(B5:B5)+SUM(B10:B10)</f></c></row>`
        + `<row r="5">${inline('A5', '{{sales.item}}')}${inline('B5', '{{sales.amount}}')}<c r="C5"><f>B5/$B$6</f></c></row>`
        + `<row r="6">${inline('A6', 'Sales total')}<c r="B6"><f>SUM(B5:B5)</f></c></row>`
        + `<row r="10">${inline('A10', '{{costs.item}}')}${inline('B10', '{{costs.amount}}')}</row>`
        + `<row r="11">${inline('A11', 'Costs total')}<c r="B11"><f>SUM(B10:B10)</f></c></row>`
    return oneSheet({ workbook, rows })
}

const TWO_AREA_REFERENCES = ["'Data'!$B$5:$B$5", "'Data'!$B$10:$B$10", "'Data'!$B$6"]

function anchor(kind, fromRow, toRow, id) {
    const from = `<xdr:from><xdr:col>1</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${fromRow}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from>`
    const to = toRow === undefined ? '' : `<xdr:to><xdr:col>4</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>${toRow}</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to>`
    const body = `<xdr:sp><xdr:nvSpPr><xdr:cNvPr id="${id}" name="S${id}"/><xdr:cNvSpPr/></xdr:nvSpPr><xdr:spPr/></xdr:sp><xdr:clientData/>`
    if (kind === 'absolute') return `<xdr:absoluteAnchor><xdr:pos x="0" y="0"/><xdr:ext cx="10" cy="10"/>${body}</xdr:absoluteAnchor>`
    return `<xdr:${kind}>${from}${to}${body}</xdr:${kind}>`
}

function drawingPackage(drawing, chart, sheets = ['Data']) {
    const overrides = {
        'xl/worksheets/sheet1.xml': WORKSHEET,
        'xl/drawings/drawing1.xml': `${CT}.drawing+xml`
    }
    const parts = {
        'xl/workbook.xml': workbookXml('<calcPr calcId="1"/>', sheets),
        'xl/_rels/workbook.xml.rels': workbookRels(sheets.length),
        'xl/worksheets/sheet1.xml': worksheet(`<row r="5">${inline('A5', '{{x}}')}${inline('B5', '{{y}}')}${inline('C5', '{{z}}')}${inline('D5', '{{p}}')}${inline('E5', '{{q}}')}</row><row r="9"><c r="A9"><v>1</v></c></row>`, '<drawing r:id="rId1"/>'),
        'xl/worksheets/_rels/sheet1.xml.rels': sheetRels(['drawing', '../drawings/drawing1.xml']),
        'xl/drawings/drawing1.xml': drawing,
        'xl/drawings/_rels/drawing1.xml.rels': rels(`<Relationship Id="rId1" Type="${REL_NS}/chart" Target="../charts/chart1.xml"/>`)
    }
    if (chart !== undefined) {
        overrides['xl/charts/chart1.xml'] = `${CT}.drawingml.chart+xml`
        parts['xl/charts/chart1.xml'] = chart
    }
    for (let index = 2; index <= sheets.length; index++) {
        overrides[`xl/worksheets/sheet${index}.xml`] = WORKSHEET
        parts[`xl/worksheets/sheet${index}.xml`] = worksheet('<row r="1"><c r="A1"><v>1</v></c></row><row r="2"><c r="A2"><v>2</v></c></row>')
    }
    return buildPackage({ parts, overrides })
}

function drawingXml(anchors) {
    return `<?xml version="1.0"?><xdr:wsDr xmlns:xdr="${XDR_NS}" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">${anchors}</xdr:wsDr>`
}

function numberCache(count) {
    let points = ''
    for (let index = 0; index < count; index++) points += `<c:pt idx="${index}"><c:v>${index + 1}</c:v></c:pt>`
    return `<c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="${count}"/>${points}</c:numCache>`
}

function stringCache(count) {
    let points = ''
    for (let index = 0; index < count; index++) points += `<c:pt idx="${index}"><c:v>s${index}</c:v></c:pt>`
    return `<c:strCache><c:ptCount val="${count}"/>${points}</c:strCache>`
}

function numRef(formula, count) {
    return `<c:numRef><c:f>${formula}</c:f>${numberCache(count)}</c:numRef>`
}

function strRef(formula, count) {
    return `<c:strRef><c:f>${formula}</c:f>${stringCache(count)}</c:strRef>`
}

const chartKinds = `<?xml version="1.0"?><c:chartSpace xmlns:c="${CHART_NS}"><c:chart><c:plotArea>`
    + `<c:scatterChart><c:ser><c:tx>${strRef('Data!$A$4', 1)}</c:tx><c:xVal>${numRef('Data!$A$5', 1)}</c:xVal><c:yVal>${numRef('Data!$B$5:$B$5', 1)}</c:yVal></c:ser></c:scatterChart>`
    + `<c:bubbleChart><c:ser><c:xVal>${numRef('Data!$A$5', 1)}</c:xVal><c:yVal>${numRef('Data!$B$5', 1)}</c:yVal><c:bubbleSize>${numRef('Data!$C$5', 1)}</c:bubbleSize></c:ser></c:bubbleChart>`
    + `<c:barChart><c:ser><c:cat><c:multiLvlStrRef><c:f>Data!$D$5:$E$5</c:f><c:multiLvlStrCache><c:ptCount val="1"/><c:lvl><c:pt idx="0"><c:v>a</c:v></c:pt></c:lvl></c:multiLvlStrCache></c:multiLvlStrRef></c:cat><c:val>${numRef('Other!$A$1:$A$2', 2)}</c:val></c:ser>`
    + `<c:ser><c:cat>${strRef('Data!$D$9', 1)}</c:cat><c:val>${numRef('Data!$C$3', 1)}</c:val></c:ser>`
    + `<c:ser><c:tx>${strRef('Data!$A$5', 1)}</c:tx><c:cat>${strRef('Other!$A$1', 1)}</c:cat><c:val>${numRef("'Other'!$A$1:$A$2", 2)}</c:val></c:ser>`
    + `<c:ser><c:val><c:numLit><c:ptCount val="1"/></c:numLit></c:val></c:ser></c:barChart>`
    + `</c:plotArea></c:chart></c:chartSpace>`

function tablePackage() {
    const table1 = `<?xml version="1.0"?><table xmlns="${MAIN_NS}" id="1" name="Sales" displayName="Sales" ref="A4:C5" totalsRowCount="0"><autoFilter ref="A4:C5"/><sortState ref="A5:C5"><sortCondition ref="B5:B5"/><sortCondition ref="C6:C7"/><sortCondition/></sortState><tableColumns count="3"><tableColumn id="1" name="x"/><tableColumn id="2" name="y"><calculatedColumnFormula>Data!$C$5*2</calculatedColumnFormula></tableColumn><tableColumn id="3" name="z"><totalsRowFormula>SUM(Data!$C$5:$C$5)</totalsRowFormula><calculatedColumnFormula></calculatedColumnFormula></tableColumn></tableColumns></table>`
    const table2 = `<?xml version="1.0"?><table xmlns="${MAIN_NS}" id="2" name="Other" displayName="Other" ref="A1:B3"><autoFilter ref="A1:B3"/><tableColumns count="2"><tableColumn id="1" name="p"/><tableColumn id="2" name="q"><calculatedColumnFormula>Data!$C$5+Data!$C$6</calculatedColumnFormula></tableColumn></tableColumns></table>`
    return buildPackage({
        overrides: {
            'xl/worksheets/sheet1.xml': WORKSHEET, 'xl/worksheets/sheet2.xml': WORKSHEET,
            'xl/tables/table1.xml': `${CT}.spreadsheetml.table+xml`, 'xl/tables/table2.xml': `${CT}.spreadsheetml.table+xml`
        },
        parts: {
            'xl/workbook.xml': workbookXml('<calcPr calcId="1"/>', ['Data', 'Other']),
            'xl/_rels/workbook.xml.rels': workbookRels(2),
            'xl/worksheets/sheet1.xml': worksheet(`<row r="4">${inline('A4', 'x')}${inline('B4', 'y')}${inline('C4', 'z')}</row><row r="5">${inline('A5', '{{x}}')}${inline('B5', '{{y}}')}${inline('C5', '{{z}}')}</row><row r="6"><c r="C6"><v>1</v></c></row>`, '<tableParts count="1"><tablePart r:id="rId1"/></tableParts>'),
            'xl/worksheets/_rels/sheet1.xml.rels': sheetRels(['table', '../tables/table1.xml']),
            'xl/worksheets/sheet2.xml': worksheet('<row r="1"><c r="A1"><v>1</v></c></row>', '<tableParts count="1"><tablePart r:id="rId1"/></tableParts>'),
            'xl/worksheets/_rels/sheet2.xml.rels': sheetRels(['table', '../tables/table2.xml']),
            'xl/tables/table1.xml': table1,
            'xl/tables/table2.xml': table2
        }
    })
}

const FOLLOWERS_WORKBOOK = workbookXml('<pivotCaches><pivotCache cacheId="1" r:id="rId9"/></pivotCaches><extLst/>')
const dateObjects = count => {
    const objects = []
    for (let index = 1; index <= count; index++) {
        objects.push({ d1: new Date(2023, 0, index), d2: new Date(2023, 1, index), d3: new Date(2023, 2, index, 10, 30, 5) })
    }
    return objects
}

const scenarios = []

function scenario(name, input, options) {
    scenarios.push({ name, input, ...options })
}

const rowsCall = count => ({ default: count })
const none = []

scenario('workbook-template-type-calc-chain', oneSheet({
    mainType: `${CT}.spreadsheetml.template.main+xml`,
    workbook: workbookXml(''),
    extraParts: {
        'xl/calcChain.xml': `<?xml version="1.0"?><calcChain xmlns="${MAIN_NS}"><c r="B6" i="1"/></calcChain>`,
        'xl/_rels/workbook.xml.rels': workbookRels(1, `<Relationship Id="rId5" Type="${REL_NS}/calcChain" Target="calcChain.xml"/>`)
    },
    extraOverrides: { 'xl/CalcChain.xml': `${CT}.spreadsheetml.calcChain+xml` }
}), { rows: rowsCall(3), description: 'A template type main part, a calc chain with an override of another case, no calcPr and no names.' })
scenario('workbook-names-before-follower', twoAreas(FOLLOWERS_WORKBOOK), { rows: { sales: 3, costs: 2 }, hiddenReferences: TWO_AREA_REFERENCES, description: 'Hidden names and calcPr before the first element that follows calcPr.' })
scenario('workbook-calcpr-only', twoAreas(workbookXml('<calcPr/>')), { rows: { sales: 3, costs: 2 }, hiddenReferences: TWO_AREA_REFERENCES, description: 'A calcPr without attributes and no definedNames: the names come before it.' })
scenario('workbook-defined-names-no-calcpr', twoAreas(workbookXml('<definedNames><definedName name="Keep">Data!$A$1</definedName><definedName name="Own">Data!$B$5:$B$5</definedName><definedName name="Text">Data!$B$6&amp;"&lt;"</definedName><definedName name="Empty"></definedName></definedNames>')), { rows: { sales: 3, costs: 2 }, hiddenReferences: TWO_AREA_REFERENCES, description: 'Names that move, an escaped formula and an empty name; names are added at the end of definedNames and calcPr at the end.' })
scenario('workbook-empty-defined-names', twoAreas(workbookXml('<definedNames/><calcPr calcId="9" fullCalcOnLoad="0"/>')), { rows: { sales: 1, costs: 1 }, hiddenReferences: TWO_AREA_REFERENCES, description: 'An empty definedNames element before calcPr with a fullCalcOnLoad that is replaced.' })

scenario('styles-no-number-formats', oneSheet({ styles: STYLES_PLAIN, rows: dateRow }), {
    objects: dateObjects(3), rows: rowsCall(3),
    styleCalls: [{ base: 0, format: 'yyyy-mm-dd' }, { base: 2, format: 'yyyy-mm-dd' }, { base: 0, format: 'yyyy-mm-dd hh:mm:ss' }],
    description: 'Date values in cells with a plain style: two number formats and three derived styles, a numFmts element is added.'
})
scenario('styles-custom-formats', oneSheet({ styles: STYLES_CUSTOM, rows: dateRow }), {
    objects: dateObjects(2), rows: rowsCall(2),
    styleCalls: [{ base: 0, format: 'yyyy-mm-dd' }, { base: 2, format: 'yyyy-mm-dd' }, { base: 0, format: 'yyyy-mm-dd hh:mm:ss' }],
    description: 'Custom number formats, a cellXfs without a valid count, attributes in another order and one that needs escaping.'
})

scenario('chart-kinds', drawingPackage(drawingXml(anchor('twoCellAnchor', 1, 12, 2)), chartKinds, ['Data', 'Other']), {
    rows: rowsCall(3), objects: 'xyzpq', description: 'Chart series of every kind, caches kept and dropped, single cells that grow.'
})
scenario('drawing-anchors', drawingPackage(
    drawingXml(
        anchor('twoCellAnchor', 1, 12, 2) + anchor('twoCellAnchor', 8, 9, 3) + anchor('oneCellAnchor', 4, undefined, 4) + anchor('oneCellAnchor', 9, undefined, 5)
        + anchor('absolute', 0, undefined, 6) + anchor('twoCellAnchor', ' 6 ', '0x7', 7) + anchor('twoCellAnchor', '1e1', '-1', 8) + anchor('twoCellAnchor', 'abc', '2.5', 9)
    ),
    undefined
), { rows: rowsCall(3), objects: 'xyzpq', description: 'Anchors above, inside and below the area, and row texts that are not plain integers.' })
scenario('table-kinds', tablePackage(), { rows: rowsCall(3), objects: 'xyz', description: 'A table on the sheet of the area with filters, a sort state and formulas, and a table on another sheet.' })

function collect() {
    const chunks = []
    const stream = new Writable({ write(chunk, _encoding, callback) { chunks.push(Buffer.from(chunk)); callback() } })
    return { stream, buffer: () => Buffer.concat(chunks) }
}

function writeJSON(path, value) {
    writeFileSync(path, JSON.stringify(value, null, 1) + '\n')
}

function plainObjects(keys, count) {
    const objects = []
    for (let index = 1; index <= count; index++) {
        const object = {}
        for (const key of keys) object[key] = key === 'p' || key === 'q' ? `t${index}` : index
        objects.push(object)
    }
    return objects
}

async function run(item) {
    const folder = join(root, item.name)
    mkdirSync(folder, { recursive: true })
    writeFileSync(join(folder, 'input.xlsx'), item.input)
    const template = await openTemplate(item.input, {})
    const areas = template.areas
    const names = Object.keys(item.rows)
    const writes = []
    for (const name of names) {
        let objects
        if (typeof item.objects === 'string') objects = plainObjects([...item.objects], item.rows[name])
        else if (Array.isArray(item.objects)) objects = item.objects
        else {
            const keys = (areas.find(area => area.name === name) ?? areas[0]).keys
            objects = plainObjects(keys.length > 0 ? keys : ['a', 'b'], item.rows[name])
        }
        writes.push({ area: name === 'default' ? null : name, count: item.rows[name], objects })
    }
    const caseInfo = {
        name: item.name, description: item.description, open: {}, values: {},
        hiddenReferences: item.hiddenReferences ?? none, styleCalls: item.styleCalls ?? none, writes
    }
    writeJSON(join(folder, 'case.json'), caseInfo)
    const sink = collect()
    const writer = template.createWriter(sink.stream, { values: {} })
    for (const write of writes) {
        if (write.area === null) await writer.writeObjects(write.objects)
        else await writer.area(write.area).writeObjects(write.objects)
    }
    const outcome = await writer.end()
    await template.close()
    writeJSON(join(folder, 'open.json'), { areas, markers: template.markers })
    writeJSON(join(folder, 'result.json'), outcome)
    const parts = unzipSync(sink.buffer())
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
console.log(`template-parts: ${scenarios.length} cases`)
