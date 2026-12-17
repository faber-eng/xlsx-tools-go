import { gzipSync } from 'node:zlib'
import { copyFileSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { strToU8, zipSync } from 'fflate'
import { openWorkbook } from '@faber-eng/xlsx-tools'
import { EOF_RECORD, biffRecord, bofRecord, buildCfb, buildWorkbookStream, buildXls, cell, cfbLayout, encodeRk, patchUint32, sstRecords, xlUnicodeString } from './build-xls.mjs'

const FIXED_TIME = new Date(2026, 0, 1)
const here = dirname(fileURLToPath(import.meta.url))
const npmFixtures = join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures')
const xlsRoot = join(here, '..', 'testdata', 'read', 'xls')
const filesRoot = join(xlsRoot, 'files')
const expectedRoot = join(xlsRoot, 'expected')

const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PACKAGE_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'

const entries = new Map()

function add(name, bytes, options) {
    if (entries.has(name)) throw new Error(`Duplicate file ${name}`)
    entries.set(name, { bytes, options })
}

function xls(records, spec = {}, cfbOptions = {}) {
    return buildXls({ sheets: [{ name: 'Data', records }], ...spec }, cfbOptions)
}

function numberRows(count) {
    const records = []
    for (let row = 0; row < count; row++) records.push(cell.number(row, 0, row))
    return records
}

function labelsInRow(count) {
    const records = []
    for (let column = 0; column < count; column++) records.push(cell.labelSst(0, column, column))
    return records
}

function filler(count) {
    const records = []
    for (let index = 0; index < count; index++) records.push(biffRecord(0x00ab, Buffer.alloc(8000)))
    return records
}

function patchUint16(file, offset, value) {
    const copy = Buffer.from(file)
    copy.writeUInt16LE(value, offset)
    return copy
}

function patchFat(file, sector, value) {
    const layout = cfbLayout(file)
    return patchUint32(file, (layout.fatSectors[0] + 1) * layout.sectorSize + sector * 4, value)
}

function directoryEntryOffset(file, entry) {
    const layout = cfbLayout(file)
    return (layout.directoryStart + 1) * layout.sectorSize + entry * 128
}

function offsetOfRecord(stream, id, occurrence = 0) {
    let seen = 0
    for (let position = 0; position + 4 <= stream.length; position += 4 + stream.readUInt16LE(position + 2)) {
        if (stream.readUInt16LE(position) === id && seen++ === occurrence) return position
    }
    throw new Error('record not found')
}

function withWorkbook(stream) {
    return buildCfb([{ name: 'Workbook', data: stream }], { minimumStreamSize: 0 })
}

function counts(total) {
    const buffer = Buffer.alloc(8)
    buffer.writeUInt32LE(total, 0)
    buffer.writeUInt32LE(total, 4)
    return buffer
}

function cellHeader(row, col, xf = 0) {
    const header = Buffer.alloc(6)
    header.writeUInt16LE(row, 0)
    header.writeUInt16LE(col, 2)
    header.writeUInt16LE(xf, 4)
    return header
}

function floatRk(value, scaled) {
    const bytes = Buffer.alloc(8)
    bytes.writeDoubleLE(value, 0)
    return ((bytes.readUInt32LE(4) & 0xfffffffc) | (scaled ? 1 : 0)) >>> 0
}

function pattern(length) {
    const data = Buffer.alloc(length)
    for (let index = 0; index < length; index++) data[index] = (index * 31 + (index >> 8)) & 0xff
    return data
}

function patternOf(length) {
    const data = Buffer.alloc(length)
    for (let index = 0; index < length; index++) data[index] = (index * 7 + (index >> 9)) & 0xff
    return data
}

const base = xls(numberRows(600))
const baseStream = buildWorkbookStream({ sheets: [{ name: 'Data', records: numberRows(600) }] })

for (const name of ['excel.xls', 'excel-1904.xls', 'excel-password.xls', 'sheetjs.xls', 'excel.xlsx', 'excel-1904.xlsx', 'excel-password.xlsx']) {
    add(name, join(npmFixtures, 'read', name))
}
add('fuzz-empty-sheet-name.xls', join(npmFixtures, 'xls-fuzz', 'empty-sheet-name.xls'))

function dateXlsx(workbookPr, tail, value) {
    const workbook = `<?xml version="1.0"?><workbook xmlns="${MAIN}" xmlns:r="${REL}" xmlns:x15="urn:x15">${workbookPr}<sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets>${tail}</workbook>`
    const styles = `<styleSheet xmlns="${MAIN}"><cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`
    const sheet = `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="${MAIN}"><sheetData><row r="1"><c r="A1" s="1"><v>${value}</v></c></row></sheetData></worksheet>`
    const parts = {
        '[Content_Types].xml': strToU8('<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>'),
        '_rels/.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/officeDocument" Target="xl/workbook.xml"/></Relationships>`),
        'xl/workbook.xml': strToU8(workbook),
        'xl/_rels/workbook.xml.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${REL}/styles" Target="styles.xml"/></Relationships>`),
        'xl/worksheets/sheet1.xml': strToU8(sheet),
        'xl/styles.xml': strToU8(styles),
    }
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

const extension = '<extLst><ext uri="{1}"><x15:workbookPr chartTrackingRefBase="1"/></ext></extLst>'
add('xlsx-1904-second-workbookpr.xlsx', dateXlsx('<workbookPr date1904="1"/>', extension, 0))
add('xlsx-1900-second-workbookpr.xlsx', dateXlsx('<workbookPr/>', extension, 1))

add('ok-label-sst.xls', xls([cell.labelSst(0, 0, 1), cell.labelSst(0, 1, 0)], { sst: sstRecords(['alpha', 'beta']) }))
const rich = biffRecord(0x00d6, Buffer.concat([cellHeader(0, 1), xlUnicodeString('rich'), Buffer.from([1, 0, 0, 0, 0, 0])]))
add('ok-label-rstring.xls', xls([cell.label(0, 0, 'plain'), rich]))
const compressed = biffRecord(0x0204, Buffer.concat([cellHeader(0, 0), xlUnicodeString('café', { high: false })]))
const uncompressed = biffRecord(0x0204, Buffer.concat([cellHeader(0, 1), xlUnicodeString('café', { high: true })]))
add('ok-string-compressed-uncompressed.xls', xls([compressed, uncompressed]))

const continueHeader = Buffer.from([6, 0, 0])
const continueFirst = biffRecord(0x00fc, Buffer.concat([counts(2), continueHeader, Buffer.from('abc', 'latin1')]))
const continueSecond = biffRecord(0x003c, Buffer.concat([Buffer.from([1]), Buffer.from('def', 'utf16le'), xlUnicodeString('tail')]))
add('ok-sst-continue-new-flag.xls', xls([cell.labelSst(0, 0, 0), cell.labelSst(0, 1, 1)], { sst: [continueFirst, continueSecond] }))
const continueStrings = ['a'.repeat(120), { text: 'é日本'.repeat(40), high: true }, 'tail']
add('ok-sst-continue-generated.xls', xls([cell.labelSst(0, 0, 0), cell.labelSst(0, 1, 1), cell.labelSst(0, 2, 2)], { sst: sstRecords(continueStrings, { maxRecordBytes: 64 }) }))
for (let split = 1; split <= 2; split++) {
    const sst = sstRecords(['one', 'two', { text: 'three', runs: 2 }], { splitInHeader: split })
    add(`ok-sst-header-split-${split}.xls`, xls([cell.labelSst(0, 0, 0), cell.labelSst(0, 1, 1), cell.labelSst(0, 2, 2)], { sst }))
}
const richStrings = [{ text: 'rich text', runs: 40, ext: 150 }, 'after', { text: '日本', high: true, ext: 90 }, 'end']
add('ok-sst-rich-phonetic-skip.xls', xls(labelsInRow(4), { sst: sstRecords(richStrings, { maxRecordBytes: 50 }) }))

add('ok-rk-forms.xls', xls([
    cell.rk(0, 0, encodeRk(5)),
    cell.rk(0, 1, encodeRk(-7)),
    cell.rk(0, 2, encodeRk(123.45)),
    cell.rk(0, 3, encodeRk(-0.5)),
    cell.rk(0, 4, floatRk(1.5, false)),
    cell.rk(0, 5, floatRk(1.5, true)),
    cell.rk(0, 6, encodeRk(536870911)),
]))
add('ok-mulrk-styles.xls', xls([cell.mulRk(0, 1, [{ rk: encodeRk(44270), xf: 1 }, { rk: encodeRk(44270), xf: 0 }])], { xfFormats: [0, 14] }))
add('ok-number.xls', xls([cell.number(0, 0, 3.14159), cell.number(0, 1, -1e-10), cell.number(0, 2, 1e15)]))
add('ok-boolerr.xls', xls([
    cell.boolErr(0, 0, 1, false), cell.boolErr(0, 1, 0, false), cell.boolErr(0, 2, 0x07, true), cell.boolErr(0, 3, 0x2a, true),
    cell.boolErr(0, 4, 0x00, true), cell.boolErr(0, 5, 0x0f, true), cell.boolErr(0, 6, 0x17, true), cell.boolErr(0, 7, 0x1d, true),
    cell.boolErr(0, 8, 0x24, true), cell.boolErr(0, 9, 0x2b, true), cell.boolErr(0, 10, 0x55, true),
]))
add('ok-formula-results.xls', xls([
    cell.formulaNumber(0, 0, 3),
    cell.formulaSpecial(0, 1, 0), ...cell.stringResult('abc'),
    cell.formulaSpecial(0, 2, 3),
    cell.formulaSpecial(0, 3, 1, 1),
    cell.formulaSpecial(0, 4, 2, 0x07),
]))
add('ok-formula-string-continue.xls', xls([cell.formulaSpecial(0, 0, 0), ...cell.stringResult('split result é text', [4, 9]), cell.number(0, 1, 2)]))
add('ok-formula-string-continue-cjk.xls', xls([cell.formulaSpecial(0, 0, 0), ...cell.stringResult('日本語文', [2]), cell.number(0, 1, 2)]))
add('ok-formula-shrfmla-string.xls', xls([cell.formulaSpecial(0, 0, 0), biffRecord(0x04bc, Buffer.alloc(12)), biffRecord(0x0221, Buffer.alloc(14)), ...cell.stringResult('kept'), cell.number(0, 1, 2)]))
add('ok-formula-string-missing.xls', xls([cell.formulaSpecial(0, 0, 0), cell.number(0, 1, 5)]))
add('ok-formula-string-missing-last.xls', xls([cell.formulaSpecial(0, 0, 0)]))

add('ok-date-builtin.xls', xls([cell.number(0, 0, 44270, 1), cell.number(0, 1, 44270.75, 2), cell.number(0, 2, 44270, 3)], { xfFormats: [0, 14, 22, 2] }))
const customFormats = [{ id: 164, code: 'yyyy-mm-dd' }, { id: 165, code: '0.00" days"' }]
for (const formatsAfterXf of [false, true]) {
    add(`ok-date-custom-format-${formatsAfterXf ? 'after' : 'before'}-xf.xls`, xls([cell.number(0, 0, 44270, 1), cell.number(0, 1, 44270, 2)], { formats: customFormats, xfFormats: [0, 164, 165], formatsAfterXf }))
}
add('ok-date-style-xf-index.xls', xls([cell.number(0, 0, 44270, 5), cell.number(0, 1, 44270, 4)], { xfFormats: [0, 0, 0, 0, 0, 14] }))
add('ok-date-1904.xls', xls([cell.number(0, 0, 0, 1)], { xfFormats: [0, 14], date1904: true }))
add('ok-date-1900-serial-1000.xls', xls([cell.number(0, 0, 1000, 1)], { xfFormats: [0, 14] }))
add('ok-date-time-format.xls', xls([cell.number(0, 0, 44270.5, 1)], { xfFormats: [0, 22] }))

add('ok-blank-mulblank.xls', xls([cell.blank(0, 0), cell.mulBlank(0, 1, 2), cell.number(0, 3, 5), cell.mulBlank(1, 0, 3)]))
add('ok-row-without-cells.xls', xls([cell.row(0), cell.row(1), cell.number(0, 0, 1), cell.row(3)]))
add('ok-missing-rows.xls', xls([cell.number(1, 0, 1), cell.number(4, 0, 2)]))
add('ok-trailing-blanks.xls', xls([cell.number(0, 0, 1), cell.blank(0, 5)]))
add('ok-out-of-column-order.xls', xls([cell.number(0, 2, 3), cell.number(0, 0, 1)]))
add('ok-rows-sort-window.xls', xls([cell.number(5, 0, 6), cell.number(1, 0, 2), cell.number(3, 0, 4), cell.number(1, 1, 22)]))
const insideWindow = numberRows(1024)
insideWindow.push(cell.number(0, 1, 1))
add('ok-rows-sort-window-1024.xls', xls(insideWindow))
add('ok-second-value-replaces-first.xls', xls([cell.number(0, 0, 1), cell.label(0, 0, 'second')]))
add('ok-embedded-chart-substream.xls', xls([cell.number(0, 0, 1), bofRecord(0x0020), cell.number(0, 5, 99), cell.number(9, 0, 99), bofRecord(0x0020), cell.number(0, 6, 98), EOF_RECORD, EOF_RECORD, cell.number(1, 0, 2)]))
add('ok-merged-cells.xls', xls([cell.label(0, 0, 'merged'), biffRecord(0x00e5, Buffer.from([1, 0, 0, 0, 0, 0, 2, 0, 0, 0]))]))
add('ok-codepage.xls', xls([cell.label(0, 0, 'café'), cell.labelSst(0, 1, 0)], { extraGlobals: [biffRecord(0x0042, Buffer.from([0xa4, 0x03]))], sst: sstRecords(['日本']) }))
add('ok-header-objects.xls', xls([cell.label(0, 0, 'id'), cell.label(0, 1, 'name'), cell.number(1, 0, 1), cell.label(1, 1, 'a'), cell.number(2, 0, 2)]))
add('ok-corner-65536th-row-256th-column.xls', xls([cell.number(0, 0, 1), cell.label(65535, 255, 'corner')]))

add('ok-sheets-list-states.xls', buildXls({ sheets: [
    { name: 'First', records: [] },
    { name: 'Second', state: 1, records: [cell.number(0, 0, 2)] },
    { name: 'Third', state: 2, records: [cell.number(0, 0, 3)] },
    { name: 'Last', records: [cell.number(0, 0, 1)] },
] }))
add('bad-sheets-list-chart-macro.xls', buildXls({ sheets: [
    { name: 'First', records: [] },
    { name: 'Second', state: 1, records: [] },
    { name: 'Chart', dt: 2, state: 2, records: [] },
    { name: 'Macro', dt: 1, records: [] },
    { name: 'Last', records: [cell.number(0, 0, 1)] },
] }))
add('ok-vba-entry-not-listed.xls', buildXls({ sheets: [{ name: 'Sheet1', records: [] }, { name: 'Module1', dt: 6, records: [] }, { name: 'Sheet2', records: [cell.number(0, 0, 1)] }] }))
add('bad-chart-sheet.xls', buildXls({ sheets: [{ name: 'Data', records: [] }, { name: 'Chart', dt: 2, records: [] }] }))
add('bad-macro-sheet.xls', buildXls({ sheets: [{ name: 'Data', records: [] }, { name: 'Macro', dt: 1, records: [] }] }))

const dataRecords = []
for (let row = 0; row < 40; row++) {
    dataRecords.push(cell.number(row, 0, row))
    dataRecords.push(cell.label(row, 1, `text ${row}`))
}
add('ok-cfb-v3.xls', xls(dataRecords, {}, { version: 3 }))
add('ok-cfb-v4.xls', xls(dataRecords, {}, { version: 4 }))
const miniStream = buildWorkbookStream({ sheets: [{ name: 'Data', records: dataRecords }] })
const miniFatBase = withWorkbook(buildWorkbookStream({ sheets: [{ name: 'Data', records: [cell.number(0, 0, 7)] }] }))
add('ok-minifat-count-above-chain.xls', patchUint32(miniFatBase, 64, 17))
add('ok-minifat-count-max.xls', patchUint32(miniFatBase, 64, 0xffffffff))
add('bad-minifat-start-outside-file.xls', patchUint32(miniFatBase, 60, 0xfffffff0))
add('ok-cfb-mini-stream.xls', buildCfb([{ name: 'Other', data: pattern(130) }, { name: 'Workbook', data: miniStream }], { minimumStreamSize: 0 }))
const largeRecords = [...dataRecords, ...filler(8)]
add('ok-cfb-reverse-sectors.xls', xls(largeRecords, {}, { reverseSectors: true }))
add('ok-cfb-truncate-last-sector.xls', xls(largeRecords, {}, { truncateLastSector: true }))
add('ok-cfb-interleave-sectors.xls', xls([...dataRecords, ...filler(100)], {}, { interleaveSectors: true }))
add('bad-cfb-workbook-in-substorage.xls', buildCfb([{ name: 'Workbook', data: miniStream, storage: 'Embedded' }]))
add('ok-cfb-workbook-and-book.xls', buildCfb([{ name: 'Book', data: pattern(5000) }, { name: 'Workbook', data: miniStream }]))

const attackStreams = []
for (let index = 0; index < 300; index++) attackStreams.push({ name: `Pad${index}`, data: patternOf(4000) })
attackStreams.push({ name: 'Workbook', data: buildWorkbookStream({ sheets: [{ name: 'Data', records: dataRecords }] }) })
add('ok-mini-chain-attack.xls', buildCfb(attackStreams, { interleaveSectors: true, minimumStreamSize: 0 }))

add('bad-filepass.xls', xls([cell.number(0, 0, 1)], { filepass: true }))
add('bad-encrypted-package.xls', buildCfb([{ name: 'EncryptionInfo', data: Buffer.alloc(100) }, { name: 'EncryptedPackage', data: Buffer.alloc(5000) }]))
add('bad-no-workbook-stream.xls', buildCfb([{ name: 'SummaryInformation', data: Buffer.alloc(5000) }]))
add('bad-biff5-book-stream.xls', buildCfb([{ name: 'Book', data: Buffer.alloc(5000) }]))
add('bad-biff5-bof-version.xls', xls([cell.number(0, 0, 1)], { biffVersion: 0x0500 }))
for (const id of [0x0009, 0x0209, 0x0409]) {
    add(`bad-raw-biff-${id.toString(16).padStart(4, '0')}.xls`, Buffer.concat([Buffer.from([id & 0xff, id >> 8, 6, 0, 0, 0, 0x10, 0, 0, 0]), Buffer.alloc(100)]))
}
add('ok-html-table.xls', Buffer.from('<html xmlns:x="urn:schemas-microsoft-com:office:excel"><body><table><tr><td>1</td></tr></table></body></html>'))
add('ok-spreadsheetml-empty-bom.xls', Buffer.from('﻿  <?xml version="1.0"?>\n<?mso-application progid="Excel.Sheet"?>\n<Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet"></Workbook>'))
add('bad-generic-xml.xls', Buffer.from('<?xml version="1.0"?><data><item/></data>'))
add('bad-cfb-below-512-bytes.xls', Buffer.concat([Buffer.from([0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1]), Buffer.alloc(100)]))
add('bad-cfb-byte-order.xls', patchUint16(base, 28, 0xfeff))
add('bad-cfb-sector-size.xls', patchUint16(base, 30, 10))
add('bad-cfb-mini-sector-size.xls', patchUint16(base, 32, 7))
add('bad-cfb-mini-cutoff.xls', patchUint32(base, 56, 1000))
add('bad-cfb-fat-chain-loop.xls', patchFat(base, 4, 3))

const bigDifat = buildCfb([{ name: 'Workbook', data: Buffer.alloc(200000) }])
const lastSector = (bigDifat.length - 512) / 512 - 1
let difatLoop = patchUint32(bigDifat, 44, 300)
difatLoop = patchUint32(difatLoop, 68, lastSector)
difatLoop = patchUint32(difatLoop, 72, 5)
for (let index = 0; index < 109; index++) difatLoop = patchUint32(difatLoop, 76 + index * 4, 0)
difatLoop = patchUint32(difatLoop, (lastSector + 1) * 512 + 508, lastSector)
add('bad-cfb-difat-loop.xls', difatLoop)

const directoryStart = cfbLayout(base).directoryStart
add('bad-cfb-directory-chain-loop.xls', patchFat(base, directoryStart, directoryStart))
add('bad-cfb-directory-tree-loop.xls', patchUint32(base, directoryEntryOffset(base, 1) + 72, 1))
add('bad-cfb-sector-past-end.xls', patchFat(base, 6, 0x00abcdef))
add('bad-cfb-special-sector-value.xls', patchFat(base, 6, 0xfffffffd))
add('bad-cfb-fat-count-above-file.xls', patchUint32(base, 44, 5000))
add('bad-cfb-fat-count-over-65536.xls', patchUint32(base, 44, 70000))
add('bad-cfb-stream-size-over-file.xls', patchUint32(base, directoryEntryOffset(base, 1) + 120, 0x7fffffff))
add('bad-cfb-chain-shorter-than-size.xls', patchFat(base, 8, 0xfffffffe))
add('bad-cfb-truncated-file.xls', base.subarray(0, 512 + 512 * 8 + 100))

add('bad-record-over-8224-bytes.xls', xls([cell.number(0, 0, 1), biffRecord(0x00ab, Buffer.alloc(8225))]))
add('bad-truncated-record.xls', withWorkbook(baseStream.subarray(0, baseStream.length - 2)))
add('bad-short-mulrk.xls', xls([biffRecord(0x00bd, Buffer.alloc(11))]))
add('bad-sst-ends-inside-string.xls', xls([cell.number(0, 0, 1)], { sst: [biffRecord(0x00fc, Buffer.concat([counts(1), Buffer.from([10, 0, 0]), Buffer.from('abc')]))] }))
const hugeExtHeader = Buffer.alloc(7)
hugeExtHeader.writeUInt16LE(1, 0)
hugeExtHeader.writeUInt8(0x04, 2)
hugeExtHeader.writeUInt32LE(0xfffffff0, 3)
add('bad-sst-huge-cbextrst.xls', xls([cell.number(0, 0, 1)], { sst: [biffRecord(0x00fc, Buffer.concat([counts(1), hugeExtHeader, Buffer.from('a')]))] }))
const twoStrings = Buffer.concat([Buffer.from([2, 0, 0]), Buffer.from('ab'), Buffer.from([2, 0, 0]), Buffer.from('cd')])
add('ok-sst-huge-count.xls', xls([cell.labelSst(0, 0, 1)], { sst: [biffRecord(0x00fc, Buffer.concat([counts(0xffffffff), twoStrings]))] }))
add('bad-sheet-offset-outside-stream.xls', withWorkbook(patchUint32(baseStream, offsetOfRecord(baseStream, 0x0085) + 4, 0x00ffffff)))
function threeSheetStream() {
    const sheets = []
    for (let index = 0; index < 3; index++) sheets.push({ name: `S${index}`, records: [cell.number(0, 0, index)] })
    return buildWorkbookStream({ sheets })
}

function sheetOffsetsOf(stream) {
    const offsets = []
    for (let index = 0; index < 3; index++) offsets.push(stream.readUInt32LE(offsetOfRecord(stream, 0x0085, index) + 4))
    return offsets
}

function withSheetOffsets(stream, offsets) {
    const copy = Buffer.from(stream)
    for (let index = 0; index < offsets.length; index++) copy.writeUInt32LE(offsets[index], offsetOfRecord(copy, 0x0085, index) + 4)
    return withWorkbook(copy)
}

const rangeStream = threeSheetStream()
const rangeOffsets = sheetOffsetsOf(rangeStream)
add('bad-sheet-offsets-same.xls', withSheetOffsets(rangeStream, [rangeOffsets[0], rangeOffsets[1], rangeOffsets[1]]))
add('bad-sheet-offset-inside-globals.xls', withSheetOffsets(rangeStream, [rangeOffsets[0], 8, rangeOffsets[2]]))
add('bad-sheet-runs-into-next.xls', withSheetOffsets(rangeStream, [rangeOffsets[0], rangeOffsets[0] + 4, rangeOffsets[2]]))
add('ok-sheet-offsets-reordered.xls', withSheetOffsets(rangeStream, [rangeOffsets[2], rangeOffsets[0], rangeOffsets[1]]))

const hostileText = 'a'.repeat(32767)
const hostileRecords = []
for (let row = 0; row < 200; row++) hostileRecords.push(cell.labelSst(row, 0, 0))
const hostileXls = xls(hostileRecords, { sst: sstRecords([hostileText]) })
add('bad-option-max-text-chars.xls', hostileXls, { maxTextChars: 1000000 })
add('ok-option-max-text-chars-large.xls', hostileXls, { maxTextChars: 1000000000 })
add('bad-sheet-without-eof.xls', withWorkbook(baseStream.subarray(0, baseStream.length - 4)))
const notBof = Buffer.from(buildWorkbookStream({ sheets: [{ name: 'Data', records: [cell.number(0, 0, 1)] }] }))
notBof.writeUInt16LE(0x0203, offsetOfRecord(notBof, 0x0809, 1))
add('bad-first-record-not-bof.xls', withWorkbook(notBof))
const nested = []
for (let level = 0; level < 17; level++) nested.push(bofRecord(0x0020))
add('bad-nested-substreams-17.xls', xls(nested))
const nested15 = []
for (let level = 0; level < 15; level++) nested15.push(bofRecord(0x0020))
add('ok-nested-substreams-16-deep.xls', xls([cell.number(0, 0, 1), ...nested15, ...nested15.map(() => EOF_RECORD), cell.number(1, 0, 2)]))
add('bad-cell-past-column-256.xls', xls([cell.number(0, 256, 1)]))
const afterWindow = numberRows(1100)
afterWindow.push(cell.number(0, 1, 1))
add('bad-row-after-sort-window.xls', xls(afterWindow))

const manySheets = []
for (let index = 0; index < 4097; index++) manySheets.push({ name: `S${index}`, records: [] })
add('bad-sheets-over-4096.xls', buildXls({ sheets: manySheets }))
add('bad-number-not-finite.xls', xls([cell.number(0, 0, 1), cell.number(0, 1, Infinity)]))
add('bad-labelsst-index-missing.xls', xls([cell.labelSst(0, 0, 5)]))

const longStrings = []
for (let index = 0; index < 200; index++) longStrings.push(`string number ${index} `.repeat(10))
add('bad-option-max-shared-string-bytes.xls', xls([cell.labelSst(0, 0, 0)], { sst: sstRecords(longStrings) }), { maxSharedStringBytes: 1000 })
add('bad-option-max-uncompressed-bytes.xls', base, { maxUncompressedBytes: 100 })
const smallFile = xls(numberRows(100))
add('bad-option-max-source-bytes.xls', smallFile, { maxSourceBytes: smallFile.length - 1 })
add('ok-option-max-source-bytes-exact.xls', smallFile, { maxSourceBytes: smallFile.length })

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

function openOptionsOf(options) {
    const result = {}
    if (options.maxUncompressedBytes !== undefined) result.maxUncompressedBytes = options.maxUncompressedBytes
    if (options.maxSourceBytes !== undefined) result.maxSourceBytes = options.maxSourceBytes
    if (options.maxTextChars !== undefined) result.maxTextChars = options.maxTextChars
    return result
}

function readOptionsOf(options) {
    const result = {}
    if (options.maxSharedStringBytes !== undefined) result.maxSharedStringBytes = options.maxSharedStringBytes
    return result
}

async function expectedFor(file, options) {
    let workbook
    try {
        workbook = await openWorkbook(file, openOptionsOf(options))
    } catch (error) {
        return { openError: error.code ?? error.name }
    }
    try {
        const result = { format: workbook.format, sheets: workbook.sheets.map(sheet => ({ name: sheet.name, index: sheet.index, state: sheet.state, type: sheet.type })), reads: [] }
        const readOptions = readOptionsOf(options)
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

rmSync(filesRoot, { recursive: true, force: true })
rmSync(expectedRoot, { recursive: true, force: true })
mkdirSync(filesRoot, { recursive: true })
mkdirSync(expectedRoot, { recursive: true })

const names = [...entries.keys()].sort()
for (const name of names) {
    const entry = entries.get(name)
    const target = join(filesRoot, name)
    if (typeof entry.bytes === 'string') copyFileSync(entry.bytes, target)
    else writeFileSync(target, entry.bytes)
    const result = await expectedFor(target, entry.options ?? {})
    const failed = result.openError !== undefined || (result.reads ?? []).some(read => read.error !== undefined)
    if (!failed && name.startsWith('bad-')) throw new Error(`${name} did not fail`)
    if (failed && name.startsWith('ok-')) throw new Error(`${name} failed`)
    const json = Buffer.from(JSON.stringify(entry.options === undefined ? result : { ...result, options: entry.options }) + '\n')
    const packed = gzipSync(json, { level: 9 })
    if (packed.length > 65536) writeFileSync(join(expectedRoot, `${name}.json.gz`), packed)
    else writeFileSync(join(expectedRoot, `${name}.json`), json)
    console.log(name, result.openError ?? (failed ? 'read error' : 'ok'))
}
