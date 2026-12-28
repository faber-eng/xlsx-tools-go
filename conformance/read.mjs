import { mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { strToU8, zipSync } from 'fflate'
const FIXED_TIME = new Date(2026, 0, 1)
import { openWorkbook } from '@faber-eng/xlsx-tools'
import { zoneDateTexts } from './zone-dates.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const writerRoot = join(here, '..', 'testdata', 'conformance')
const readRoot = join(here, '..', 'testdata', 'read')
const filesRoot = join(readRoot, 'files')
const expectedRoot = join(readRoot, 'expected')

const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PACKAGE_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'

function sheetXml(rows) {
    return `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="${MAIN}"><sheetData>${rows}</sheetData></worksheet>`
}

function sharedStringsXml(strings) {
    let items = ''
    for (const text of strings) items += `<si><t>${text}</t></si>`
    return `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="${MAIN}" count="${strings.length}" uniqueCount="${strings.length}">${items}</sst>`
}

const toBytes = value => (typeof value === 'string' ? strToU8(value) : value)

function buildXlsx(sheet, options = {}) {
    const sheetTarget = options.sheetTarget ?? 'worksheets/sheet1.xml'
    let relationships = `<Relationship Id="rId1" Type="${REL}/worksheet" Target="${sheetTarget}"/>`
    const parts = {
        '[Content_Types].xml': strToU8('<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>'),
        '_rels/.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/officeDocument" Target="xl/workbook.xml"/></Relationships>`),
        'xl/workbook.xml': strToU8(`<?xml version="1.0"?><workbook xmlns="${MAIN}" xmlns:r="${REL}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`),
        'xl/worksheets/sheet1.xml': toBytes(sheet),
    }
    if (options.sharedStrings !== undefined) {
        relationships += `<Relationship Id="rId2" Type="${REL}/sharedStrings" Target="sharedStrings.xml"/>`
        parts['xl/sharedStrings.xml'] = toBytes(options.sharedStrings)
    }
    if (options.sharedStringsRelationshipOnly) relationships += `<Relationship Id="rId2" Type="${REL}/sharedStrings" Target="sharedStrings.xml"/>`
    if (options.workbookXml !== undefined) parts['xl/workbook.xml'] = strToU8(options.workbookXml)
    relationships += options.extraRelationships ?? ''
    for (const [part, content] of Object.entries(options.extraParts ?? {})) parts[part] = toBytes(content)
    parts['xl/_rels/workbook.xml.rels'] = strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}">${relationships}</Relationships>`)
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

function patchCentralEntry(file, partName, offset, bytes, value) {
    const copy = Buffer.from(file)
    const name = Buffer.from(partName)
    for (let index = 0; index + 46 < copy.length; index++) {
        if (copy.readUInt32LE(index) !== 0x02014b50) continue
        const nameLength = copy.readUInt16LE(index + 28)
        if (copy.subarray(index + 46, index + 46 + nameLength).equals(name)) {
            if (bytes === 2) copy.writeUInt16LE(value, index + offset)
            else copy.writeUInt32LE(value, index + offset)
            return copy
        }
    }
    throw new Error(`${partName} is not in the central directory`)
}

const simpleSheet = sheetXml('<row r="1"><c r="A1"><v>1</v></c></row>')
const huge = 'x'.repeat(2 * 1048576)
const strings = []
for (let index = 0; index < 1000; index++) strings.push(`string number ${index}`)
const damagedHeader = Buffer.from(buildXlsx(simpleSheet))
damagedHeader.writeUInt32LE(0, damagedHeader.indexOf('xl/worksheets/sheet1.xml') - 30)
const goodFile = buildXlsx(simpleSheet)
const trailingSheet = '<?xml version="1.0"?><worksheet xmlns="' + MAIN + '"><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData>' + '<!-- ' + 'y'.repeat(200000) + ' --></worksheet>'

const bigSheet = sheetXml(Array.from({ length: 300 }, (unused, index) => `<row r="${index + 1}"><c r="A${index + 1}"><v>${index}</v></c></row>`).join(''))
const damageFiller = Array.from({ length: 8000 }, (unused, index) => `<row r="${index + 3}"><c r="A${index + 3}"><v>${index}</v></c></row>`).join('')
const damageBadRowSheet = sheetXml('<row r="1"><c r="A1"><v>1</v></c></row><row r="99999999"><c r="A2"><v>1</v></c></row>' + damageFiller)
const damageBadRowFile = buildXlsx(damageBadRowSheet)
const damageBadCrc = patchCentralEntry(damageBadRowFile, 'xl/worksheets/sheet1.xml', 16, 4, 0x12345678)
const budgetLimitHeader = patchCentralEntry(buildXlsx(simpleSheet), 'xl/worksheets/sheet1.xml', 24, 4, 50000000)

const rawBytes = text => Buffer.from(text, 'latin1')
const invalidSequences = ['\xE2\x82', '\xF0\x9F\x98', '\xC0\xAF', '\xED\xA0\x80', '\xF4\x90\x80\x80', '\xF5', '\xFF', '\x80', '\xE2\xE2\x82\xAC', '\xF0\x9F']
const invalidSheetRows = invalidSequences.map((sequence, index) => `<row r="${index + 1}"><c r="A${index + 1}" t="inlineStr"><is><t>a${sequence}b</t></is></c><c r="B${index + 1}" t="s"><v>${index}</v></c></row>`).join('')
const invalidSharedStrings = `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="${MAIN}" count="10" uniqueCount="10">${invalidSequences.map(sequence => `<si><t>s${sequence}t</t></si>`).join('')}</sst>`
const invalidUtf8Files = {
    'invalid-utf8-sheet-and-shared': { bytes: buildXlsx(rawBytes(sheetXml(invalidSheetRows)), { sharedStrings: rawBytes(invalidSharedStrings) }) },
    'invalid-utf8-at-end-of-text': { bytes: buildXlsx(rawBytes(sheetXml('<row r="1"><c r="A1" t="inlineStr"><is><t>x\xE2\x82</t></is></c><c r="B1" t="inlineStr"><is><t>\xF0\x9F\x98</t></is></c></row>'))) },
    'invalid-utf8-with-escape': { bytes: buildXlsx(rawBytes(sheetXml('<row r="1"><c r="A1" t="inlineStr"><is><t>_x0041_\xE2\x82_x0042_\xC3&amp;\xF0\x9F</t></is></c></row>'))) },
}

const badFiles = {
    'bad-not-zip': { bytes: Buffer.from('this is plain text, not a zip file at all') },
    'bad-empty': { bytes: Buffer.alloc(0) },
    'bad-pk-only': { bytes: Buffer.concat([Buffer.from('PK'), Buffer.alloc(100)]) },
    'bad-xls-header': { bytes: Buffer.concat([Buffer.from([0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1]), Buffer.alloc(600)]) },
    'bad-no-workbook-relationship': { bytes: Buffer.from(zipSync({ 'a.txt': strToU8('hello') }, { mtime: FIXED_TIME })) },
    'bad-doctype': { bytes: buildXlsx('<?xml version="1.0"?><!DOCTYPE foo [<!ENTITY x "boom">]><worksheet><sheetData/></worksheet>') },
    'bad-entity-reference': { bytes: buildXlsx(sheetXml('<row r="1"><c r="A1" t="inlineStr"><is><t>&boom;</t></is></c></row>')) },
    'bad-text-over-1-mib': { bytes: buildXlsx(sheetXml(`<row r="1"><c r="A1" t="inlineStr"><is><t>${huge}</t></is></c></row>`)) },
    'bad-attribute-over-1-mib': { bytes: buildXlsx(sheetXml(`<row r="1" x="${huge}"><c r="A1"><v>1</v></c></row>`)) },
    'bad-row-too-many-cells': { bytes: buildXlsx(sheetXml(`<row r="1">${'<c><v>1</v></c>'.repeat(16385)}</row>`)) },
    'bad-cell-past-xfd': { bytes: buildXlsx(sheetXml('<row r="1"><c r="XFE1"><v>1</v></c></row>')) },
    'bad-row-past-excel-limit': { bytes: buildXlsx(sheetXml('<row r="1048577"><c><v>1</v></c></row>')) },
    'bad-shared-strings-limit': { bytes: buildXlsx(simpleSheet, { sharedStrings: sharedStringsXml(strings) }), options: { maxSharedStringBytes: 4096 } },
    'bad-shared-string-index': { bytes: buildXlsx(sheetXml('<row r="1"><c r="A1" t="s"><v>5</v></c></row>'), { sharedStrings: sharedStringsXml(['a']) }) },
    'bad-not-a-number': { bytes: buildXlsx(sheetXml('<row r="1"><c r="A1"><v>abc</v></c></row>')) },
    'bad-size-smaller-than-data': { bytes: patchCentralEntry(buildXlsx(sheetXml('<row r="1"><c r="A1"><v>1</v></c></row>' + ' '.repeat(5000))), 'xl/worksheets/sheet1.xml', 24, 4, 100) },
    'bad-size-larger-than-data': { bytes: patchCentralEntry(buildXlsx(simpleSheet), 'xl/workbook.xml', 24, 4, 1000000) },
    'bad-method-12': { bytes: patchCentralEntry(buildXlsx(simpleSheet), 'xl/worksheets/sheet1.xml', 10, 2, 12) },
    'bad-encrypted-entry': { bytes: patchCentralEntry(buildXlsx(simpleSheet), 'xl/worksheets/sheet1.xml', 8, 2, 1) },
    'bad-truncated-sheet': { bytes: buildXlsx('<?xml version="1.0"?><worksheet><sheetData><row r="1"><c r="A1"><v>1</v>') },
    'bad-truncated-zip': { bytes: goodFile.subarray(0, goodFile.length - 40) },
    'bad-local-header': { bytes: damagedHeader },
    'bad-missing-sheet-part': { bytes: buildXlsx(simpleSheet, { sheetTarget: 'worksheets/missing.xml' }) },
    'bad-crc-sheet': { bytes: patchCentralEntry(goodFile, 'xl/worksheets/sheet1.xml', 16, 4, 0x12345678) },
    'bad-crc-workbook': { bytes: patchCentralEntry(goodFile, 'xl/workbook.xml', 16, 4, 0x12345678) },
    'bad-budget-total-small': { bytes: goodFile, options: { maxUncompressedBytes: 200 } },
    'bad-budget-zero': { bytes: goodFile, options: { maxUncompressedBytes: 0 } },
    'bad-budget-sheet-above-rest': { bytes: buildXlsx(bigSheet), options: { maxUncompressedBytes: 2000 } },
    'bad-budget-declared-size': { bytes: budgetLimitHeader, options: { maxUncompressedBytes: 1000000 } },
    'bad-damage-bad-row-good-crc': { bytes: damageBadRowFile },
    'bad-damage-bad-row-bad-crc': { bytes: damageBadCrc },
    'bad-damage-bad-crc-only': { bytes: patchCentralEntry(buildXlsx(sheetXml('<row r="1"><c r="A1"><v>1</v></c></row>' + damageFiller)), 'xl/worksheets/sheet1.xml', 16, 4, 0x12345678) },
    'bad-damage-bad-row-bad-crc-small-size': { bytes: patchCentralEntry(damageBadCrc, 'xl/worksheets/sheet1.xml', 24, 4, 196608) },
    'bad-crc-after-sheet-data': { bytes: patchCentralEntry(buildXlsx(trailingSheet), 'xl/worksheets/sheet1.xml', 16, 4, 0x12345678) },
}

function listFiles(directory) {
    const result = []
    for (const name of readdirSync(directory).sort()) {
        const path = join(directory, name)
        if (statSync(path).isDirectory()) result.push(...listFiles(path))
        else result.push(path)
    }
    return result
}

function zipWriterCase(directory) {
    const parts = {}
    for (const path of listFiles(directory)) parts[relative(directory, path).split('\\').join('/')] = readFileSync(path)
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

for (const name of readdirSync(filesRoot)) {
    if (name.startsWith('writer-') || name.startsWith('invalid-utf8-') || name.startsWith('sheet-types-') || name.startsWith('bad-') || name.startsWith('budget-') || name.startsWith('iso-date-')) rmSync(join(filesRoot, name))
}
rmSync(expectedRoot, { recursive: true, force: true })
mkdirSync(expectedRoot, { recursive: true })

for (const name of readdirSync(writerRoot).sort()) {
    const directory = join(writerRoot, name)
    if (!statSync(directory).isDirectory() || name.startsWith('_') || name === 'template' || name === 'template-parts') continue
    if (listFiles(directory).some(path => path.endsWith('error.txt'))) continue
    writeFileSync(join(filesRoot, `writer-${name}.xlsx`), zipWriterCase(directory))
}
const chartFirstWorkbook = `<?xml version="1.0"?><workbook xmlns="${MAIN}" xmlns:r="${REL}"><sheets><sheet name="Chart1" sheetId="1" r:id="rId9"/><sheet name="Data" sheetId="2" r:id="rId1"/><sheet name=" " sheetId="3" state="veryHidden" r:id=""/></sheets></workbook>`
const sheetTypeFiles = {
    'bad-sheet-types-chart-first': {
        bytes: buildXlsx(sheetXml('<row r="1"><c r="A1"><v>5</v></c></row>'), {
            workbookXml: chartFirstWorkbook,
            extraRelationships: `<Relationship Id="rId9" Type="${REL}/chartsheet" Target="chartsheets/sheet1.xml"/>`,
            extraParts: { 'xl/chartsheets/sheet1.xml': `<chartsheet xmlns="${MAIN}"/>` },
        }),
    },
    'sheet-types-shared-strings-part-missing': { bytes: buildXlsx(simpleSheet, { sharedStringsRelationshipOnly: true }) },
    'bad-sheet-types-shared-strings-part-missing-cell': { bytes: buildXlsx(sheetXml('<row r="1"><c r="A1" t="s"><v>0</v></c></row>'), { sharedStringsRelationshipOnly: true }) },
}
const zoneDateRows = zoneDateTexts.map((text, index) => `<row r="${index + 1}"><c r="A${index + 1}" t="d"><v>${text}</v></c><c r="B${index + 1}" t="inlineStr"><is><t xml:space="preserve">${text}</t></is></c></row>`).join('')
const zoneDateFiles = {
    'iso-date-zone-t-d-cells': { bytes: buildXlsx(sheetXml(zoneDateRows)) },
}
const goodBudgets = {
    ...sheetTypeFiles,
    ...zoneDateFiles,
    ...invalidUtf8Files,
    'budget-ok-large': { bytes: buildXlsx(bigSheet), options: { maxUncompressedBytes: 10000000 } },
    'budget-ok-small-file': { bytes: goodFile, options: { maxUncompressedBytes: 100000 } },
}
const badOptions = {}
for (const [name, entry] of Object.entries({ ...badFiles, ...goodBudgets })) {
    writeFileSync(join(filesRoot, `${name}.xlsx`), entry.bytes)
    badOptions[`${name}.xlsx`] = entry.options ?? {}
}

function encodeValue(value) {
    if (value === null) return null
    if (value instanceof Date) return { date: Number.isNaN(value.getTime()) ? null : value.toISOString() }
    if (typeof value === 'number' && !Number.isFinite(value)) return { number: String(value) }
    return value
}

const modes = [
    { name: 'utc', options: { dateTimeZone: 'utc' } },
    { name: 'serial', options: { dates: false, dateTimeZone: 'utc' } },
    { name: 'blank', options: { dateTimeZone: 'utc', blankRows: true } },
]

async function collectRows(workbook, sheet, options, shape) {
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

async function expectedFor(file, options) {
    const { maxUncompressedBytes, ...readOptions } = options
    let workbook
    try {
        workbook = await openWorkbook(file, maxUncompressedBytes === undefined ? undefined : { maxUncompressedBytes })
    } catch (error) {
        return { openError: error.code ?? error.name }
    }
    try {
        const result = { sheets: workbook.sheets.map(sheet => ({ name: sheet.name, index: sheet.index, state: sheet.state, type: sheet.type })), reads: [] }
        for (const sheet of workbook.sheets) {
            for (const mode of modes) {
                const read = await collectRows(workbook, sheet.index, { ...mode.options, ...readOptions }, 'rows')
                result.reads.push({ sheet: sheet.index, mode: mode.name, ...read })
            }
            const objects = await collectRows(workbook, sheet.index, { dateTimeZone: 'utc', ...readOptions }, 'objects')
            result.reads.push({ sheet: sheet.index, mode: 'objects', ...objects })
        }
        return result
    } finally {
        await workbook.close()
    }
}

for (const name of readdirSync(filesRoot).sort()) {
    if (!name.endsWith('.xlsx')) continue
    const result = await expectedFor(join(filesRoot, name), badOptions[name] ?? {})
    const failed = result.openError !== undefined || (result.reads ?? []).some(read => read.error !== undefined)
    if (!failed && name.startsWith('bad-')) throw new Error(`${name} did not fail`)
    const options = badOptions[name]
    writeFileSync(join(expectedRoot, `${name}.json`), JSON.stringify(options === undefined ? result : { ...result, options }) + '\n')
    console.log(name, result.openError ?? (failed ? 'read error' : 'ok'))
}
