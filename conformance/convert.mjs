import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { strToU8, unzipSync, zipSync } from 'fflate'
import { createXlsxWriter, csvToXlsx, jsonToXlsx, xlsToXlsx, xlsxToCsv, xlsxToJson } from '@faber-eng/xlsx-tools'
import { buildXls, cell, sstRecords } from './build-xls.mjs'
import { SAMPLES } from './encoded-samples.mjs'
import { zoneDateTexts } from './zone-dates.mjs'

const FIXED_TIME = new Date(2026, 0, 1)
const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'convert')
const npmReadFixtures = join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures', 'read')
const npmFuzzFixtures = join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures', 'xls-fuzz')
const EXCEL_SOURCE = '../../read/xls/files/excel.xls'

const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const PACKAGE_REL = 'http://schemas.openxmlformats.org/package/2006/relationships'

function collector() {
    const chunks = []
    const stream = new Writable({
        write(chunk, encoding, done) {
            chunks.push(chunk)
            done()
        },
    })
    return { stream, bytes: () => Buffer.concat(chunks) }
}

function refixZip(bytes) {
    const parts = unzipSync(new Uint8Array(bytes))
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

async function xlsxFile(sheets, options = {}) {
    const output = collector()
    const writer = createXlsxWriter(output.stream, { dateTimeZone: 'utc', ...options })
    let first = true
    for (const sheet of sheets) {
        await writer.addSheet(sheet.name, sheet.options)
        first = false
        const rows = []
        for (const values of sheet.rows) {
            const cells = []
            for (const value of values) cells.push(value && value.cell ? value.cell : { value })
            rows.push({ cells })
        }
        await writer.writeRows(rows)
    }
    if (first) await writer.writeRows([])
    await writer.end()
    await new Promise(resolve => output.stream.end(resolve))
    return refixZip(output.bytes())
}

function rawXlsx(sheetRows, extra = {}) {
    const sheet = `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="${MAIN}"><sheetData>${sheetRows}</sheetData></worksheet>`
    const parts = {
        '[Content_Types].xml': strToU8('<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>'),
        '_rels/.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/officeDocument" Target="xl/workbook.xml"/></Relationships>`),
        'xl/workbook.xml': strToU8(`<?xml version="1.0"?><workbook xmlns="${MAIN}" xmlns:r="${REL}"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`),
        'xl/_rels/workbook.xml.rels': strToU8(`<?xml version="1.0"?><Relationships xmlns="${PACKAGE_REL}"><Relationship Id="rId1" Type="${REL}/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`),
        'xl/worksheets/sheet1.xml': strToU8(sheet),
        ...extra,
    }
    return Buffer.from(zipSync(parts, { level: 6, mtime: FIXED_TIME }))
}

const date = text => new Date(text)
const many = (count, make) => {
    const result = []
    for (let index = 0; index < count; index++) result.push(make(index))
    return result
}

const MIXED_ROWS = [
    ['Name', 'Note', 'Amount', 'Flag', 'When'],
    ['plain', 'a,b', 1.5, true, date('2024-01-31T00:00:00Z')],
    ['has "quote"', 'line1\nline2', -0.1, false, date('2024-01-31T13:45:10Z')],
    [' leading', 'trailing ', 1e21, true, date('2024-02-29T23:59:59.123Z')],
    ['=SUM(A1)', '+1', 0.1 + 0.2, false, date('1999-12-31T00:00:00Z')],
    ['-x', '@user', 1e-7, true, null],
    ['\tTab', '\rCR', 123456789012, false, date('2024-01-31T00:00:00.001Z')],
    ['', '', null, null, null],
    ['semi;colon', 'pipe|bar', 100, true, date('2000-01-01T12:00:00Z')],
    ['unicode é ü 漢字 😀', 'tab\there', -0, false, null],
]

const quotes = [
    'id,name,note',
    '1,"Smith, John","He said ""hi"""',
    '2,"multi\r\nline","two\nlines"',
    '3,,',
    '4,plain,"trailing",',
    '',
    '5,"",""',
].join('\r\n')

const typeRows = [
    'text,value',
    'leading zero,007',
    'twelve digits,123456789012',
    'eleven digits,12345678901',
    'sixteen digits,1234567890123456',
    'plus,+5',
    'spaces, 7 ',
    'exp,1e5',
    'negative,-3',
    'decimal,0.5',
    'dot lead,.5',
    'dot trail,5.',
    'grouped,"1,234"',
    'true,TRUE',
    'false,FALSE',
    'lower,true',
    'yes,yes',
    'date,2024-01-31',
    'bad date,2024-13-45',
    'datetime,2024-01-31 10:30',
    'datetime T,2024-01-31T10:30:15',
    'datetime ms,2024-01-31T10:30:15.123',
    'datetime 4ms,2024-01-31T10:30:15.1234',
    'datetime offset,2024-01-31T10:30:00Z',
    'too early,1800-01-01',
    'minus zero,-0',
    'hex,0x10',
    'infinity,Infinity',
    'formula,=1+1',
    'formula plus,+SUM(A1)',
    'at,@A1',
].join('\n')

const wideRecord = count => many(count, index => `c${index}`).join(',')
const emojis = count => '😀'.repeat(count)

function wideSampleCsv(late) {
    const rows = []
    for (let row = 0; row < 200; row++) {
        const fields = new Array(1000).fill('a')
        if (row === (late ? 150 : 100)) fields[3] = 'w'.repeat(40)
        rows.push(fields.join(','))
    }
    return rows.join('\n') + '\n'
}

const raw = text => Buffer.from(text, 'latin1')
const pad = count => 'p'.repeat(count)
const BAD_SEQUENCES = [
    '\xE2\x82', '\xF0\x9F\x98', '\xF0\x9F', '\xF0', '\xC3', '\xE2',
    '\xC0\xAF', '\xC1\xBF', '\xE0\x80\xAF', '\xE0\x9F\xBF', '\xF0\x80\x80\xAF', '\xF0\x8F\xBF\xBF',
    '\xED\xA0\x80', '\xED\xBF\xBF', '\xED\xA0\x80\xED\xB0\x80',
    '\xF4\x90\x80\x80', '\xF4\x8F\xBF', '\xF5\x80\x80\x80', '\xF8\x88\x80\x80\x80', '\xFC\x84\x80\x80\x80\x80',
    '\xFE', '\xFF', '\xF5', '\xF6', '\xF7', '\xF8', '\xF9', '\xFA', '\xFB', '\xFC', '\xFD',
    '\x80', '\xBF', '\x80\x80\x80', '\xC2', '\xC2\xC2\xA9', '\xE2\xE2\x82\xAC', '\xE2\x82\xE2\x82\xAC',
]

function csvPadding(length) {
    let text = ''
    while (length >= 200) {
        text += pad(99) + '\n'
        length -= 100
    }
    return text + pad(length - 1) + '\n'
}

function badCsv(sequences) {
    const lines = ['a,b,c']
    for (const sequence of sequences) lines.push(`x${sequence}y,${sequence},${sequence}${sequence}z`)
    return lines.join('\n') + '\n'
}

function badNdjson(sequences) {
    const lines = []
    for (const sequence of sequences) lines.push(`{"a":"x${sequence}y","b":"${sequence}","c":"${sequence}${sequence}z"}`)
    return lines.join('\n') + '\n'
}

function boundaryCases(prefix, make) {
    const cases = []
    for (const position of [65533, 65534, 65535, 65536, 65537]) {
        cases.push({ name: `${prefix}-invalid-utf8-chunk-boundary-2byte-${position}`, input: raw(make(position, '\xE2\x82', 'x')) })
        cases.push({ name: `${prefix}-invalid-utf8-chunk-boundary-3byte-${position}`, input: raw(make(position, '\xF0\x9F\x98', '\xF0\x9F\x98\x80')) })
        cases.push({ name: `${prefix}-valid-utf8-chunk-boundary-${position}`, input: raw(make(position, '\xE2\x82\xAC', 'x')) })
    }
    return cases
}

const csvCases = [
    { name: 'csv-quotes-and-newlines', input: quotes },
    { name: 'csv-no-final-newline', input: 'a,b\r\n1,2' },
    { name: 'csv-cr-only', input: 'a,b\r1,2\r3,4\r' },
    { name: 'csv-bom-semicolon-auto', input: Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('name;qty\nx;1\ny;2\n', 'utf8')]) },
    { name: 'csv-auto-tab', input: 'a\tb\tc\n1\t2\t3\n' },
    { name: 'csv-auto-pipe', input: 'a|b|c\n1|2|3\n' },
    { name: 'csv-auto-quoted-first-line', input: '"a,b,c";"d";"e"\n1;2;3\n' },
    { name: 'csv-auto-default-comma', input: 'abc\ndef\n' },
    { name: 'csv-explicit-pipe', input: 'a|b,c\n1|2,3\n', options: { delimiter: '|' } },
    { name: 'csv-latin1', input: Buffer.from('nom;prix\ncafé;1,5\nüñî;2\n', 'latin1'), options: { encoding: 'latin1' } },
    { name: 'csv-latin1-bom-wins-over-option', input: Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('a,b\n1,2\n', 'latin1')]), options: { encoding: 'latin1' } },
    { name: 'csv-latin1-is-windows-1252', input: raw('a,b\n\x80,\x82\x83\x84\x85\x93\x94\x99\n\xe9,\xff\n\x81\x8d\x8f\x90\x9d,x\n'), options: { encoding: 'latin1' } },
    { name: 'csv-latin1-label-iso-8859-1', input: raw('a,b\n\x80\xe9,\x93\n'), options: { encoding: 'ISO-8859-1' } },
    { name: 'csv-utf16le-bom-no-option', input: Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from('name;qty\r\néa;1\r\n😀;2\r\n', 'utf16le')]) },
    { name: 'csv-utf16be-bom-no-option', input: Buffer.concat([Buffer.from([0xfe, 0xff]), Buffer.from('name;qty\r\néa;1\r\n😀;2\r\n', 'utf16le').swap16()]) },
    { name: 'csv-utf16le-bom-wins-over-utf8-option', input: Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from('a,b\n1,é\n', 'utf16le')]), options: { encoding: 'utf8' } },
    { name: 'csv-utf16be-bom-wins-over-latin1-option', input: Buffer.concat([Buffer.from([0xfe, 0xff]), Buffer.from('a,b\n1,é\n', 'utf16le').swap16()]), options: { encoding: 'latin1' } },
    { name: 'csv-utf16le-bom-wins-over-shift-jis-option', input: Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from('a,b\n1,日本\n', 'utf16le')]), options: { encoding: 'shift_jis' } },
    { name: 'csv-utf16be-no-bom-option', input: Buffer.from('a,b\n1,é\n', 'utf16le').swap16(), options: { encoding: 'utf-16be' } },
    { name: 'csv-utf16le-no-bom-option-label', input: Buffer.from('a,b\n1,é😀\n', 'utf16le'), options: { encoding: 'UTF-16LE' } },
    { name: 'csv-utf16le-odd-length', input: Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from('a,b\n1,2\n', 'utf16le'), Buffer.from([0x41])]) },
    { name: 'csv-utf16be-odd-length', input: Buffer.concat([Buffer.from([0xfe, 0xff]), Buffer.from('a,b\n1,2\n', 'utf16le').swap16(), Buffer.from([0x41])]) },
    { name: 'csv-bom-only-one-byte-input', input: Buffer.from([0xef]) },
    { name: 'csv-bom-only-two-byte-input-utf16', input: Buffer.from([0xff, 0xfe]) },
    { name: 'csv-bom-only-utf8', input: Buffer.from([0xef, 0xbb, 0xbf]) },
    { name: 'csv-bom-utf8-then-quote', input: Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('"a","b"\n1,2\n')]) },
    { name: 'csv-utf16le', input: Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from('name;qty\r\néa;1\r\n😀;2\r\n', 'utf16le')]), options: { encoding: 'utf16le' } },
    { name: 'csv-types', input: typeRows },
    { name: 'csv-types-off', input: typeRows, options: { types: false } },
    { name: 'csv-types-zone-dates', input: 'text,value\n' + zoneDateTexts.map(text => `"${text}",${text}`).join('\n') + '\n' },
    { name: 'csv-types-off-zone-dates', input: 'text,value\n' + zoneDateTexts.map(text => `"${text}",${text}`).join('\n') + '\n', options: { types: false } },
    { name: 'csv-no-header', input: '1,2\n3,4\n', options: { header: false } },
    { name: 'csv-no-header-types-off', input: '007,x\n3,4\n', options: { header: false, types: false } },
    { name: 'csv-ragged', input: 'a,b,c\n1\n1,2,3,4\n\n5,6\n' },
    { name: 'csv-keep-empty-lines', input: 'a,b\n1,2\n\n3,4\n\n', options: { skipEmptyLines: false } },
    { name: 'csv-empty-quoted-field-line', input: 'a\n""\n\nb\n' },
    { name: 'csv-header-only', input: 'a,b,c\n' },
    { name: 'csv-empty-input', input: '' },
    { name: 'csv-only-newlines', input: '\n\n\n' },
    { name: 'csv-quote-inside-unquoted', input: 'a,b\nx"y,z\n"ab"cd,e\n' },
    { name: 'csv-trailing-delimiter', input: 'a,b,\n1,2,\n' },
    { name: 'csv-sheet-name-and-widths', input: 'a,b\nlong text value here,2\n', options: { sheetName: 'Data', columnWidths: [20, 10] } },
    { name: 'csv-freeze-rows-option', input: 'a,b\n1,2\n3,4\n', options: { freezeRows: 2 } },
    { name: 'csv-field-32767-ok', input: `a,b\n${'x'.repeat(32767)},1\n` },
    { name: 'csv-field-emoji-16383-plus-one-ok', input: `a\n${emojis(16383)}x\n` },
    { name: 'csv-overflow-newsheet', input: ['id,name'].concat(many(11, index => `${index},row ${index}`)).join('\n') + '\n', options: { maxRows: 5, sheetOverflow: 'newSheet', sheetName: 'Orders' } },
    { name: 'csv-overflow-newsheet-no-header', input: many(7, index => `${index},v`).join('\n') + '\n', options: { maxRows: 3, sheetOverflow: 'newSheet', header: false } },
    { name: 'csv-overflow-newsheet-long-name', input: many(6, index => `${index}`).join('\n') + '\n', options: { maxRows: 2, sheetOverflow: 'newSheet', sheetName: 'ABCDEFGHIJKLMNOPQRSTUVWXYZ12345' } },
    { name: 'csv-overflow-newsheet-header-fills', input: 'a\n1\n2\n', options: { maxRows: 1, sheetOverflow: 'newSheet' } },
    { name: 'csv-overflow-error', input: many(8, index => `${index}`).join('\n') + '\n', options: { maxRows: 4 } },
    { name: 'csv-error-field-too-long', input: `a,b\n1,2\n${'x'.repeat(32768)},1\n` },
    { name: 'csv-error-field-emoji-too-long', input: `a\n${emojis(16384)}\n` },
    { name: 'csv-error-unclosed-quote', input: 'a,b\n1,"2\n3,4\n' },
    { name: 'csv-error-unclosed-quote-long', input: `a,b\n1,"${'x'.repeat(40000)}\n` },
    { name: 'csv-error-too-many-fields', input: `a\n${wideRecord(16385)}\n` },
    { name: 'csv-fields-16384-ok', input: `${wideRecord(16384)}\n` },
    { name: 'csv-wide-sample-budget', input: wideSampleCsv(false), options: { header: false } },
    { name: 'csv-wide-sample-budget-late-value', input: wideSampleCsv(true), options: { header: false } },
    { name: 'csv-invalid-utf8-sequences', input: raw(badCsv(BAD_SEQUENCES)) },
    { name: 'csv-invalid-utf8-truncated-at-end-2', input: raw('a,b\n1,x\xE2\x82') },
    { name: 'csv-invalid-utf8-truncated-at-end-3', input: raw('a,b\n1,x\xF0\x9F\x98') },
    { name: 'csv-invalid-utf8-truncated-at-end-1', input: raw('a,b\n1,x\xC3') },
    { name: 'csv-invalid-utf8-quoted', input: raw('a,b\n"x\xE2\x82","\xF0\x9F\x98 ""q"" \xC0\xAF"\n') },
    { name: 'csv-invalid-utf8-header', input: raw('a\xE2\x82,b\xED\xA0\x80\n1,2\n') },
    { name: 'csv-invalid-utf8-types-off', input: raw(badCsv(BAD_SEQUENCES.slice(0, 12))), options: { types: false } },
    { name: 'csv-invalid-utf8-width', input: raw(`a,b\n${'\xE2\x82'.repeat(60)},${'\xF0\x9F\x98'.repeat(30)}\n${'z'.repeat(20)},1\n`) },
    { name: 'csv-invalid-utf8-valid-neighbours', input: raw('a,b\n\xC3\xA9\xE2\x82\xC3\xA9,\xF0\x9F\x98\x80\xF0\x9F\x98\xF0\x9F\x98\x80\n') },
    ...boundaryCases('csv', (position, bad, after) => 'a,b\n' + csvPadding(position - 4) + bad + after + ',1\n'),
    { name: 'csv-error-bad-delimiter-option', input: 'a\n', options: { delimiter: ';;' } },
    { name: 'csv-error-quote-delimiter-option', input: 'a\n', options: { delimiter: '"' } },
    { name: 'csv-encoding-ascii-is-windows-1252', input: raw('a,b\n\x80,\x9f\n'), options: { encoding: 'ascii' } },
    { name: 'csv-error-encoding-option', input: 'a\n', options: { encoding: 'iso-2022-jp' } },
    { name: 'csv-error-encoding-option-utf32', input: 'a\n', options: { encoding: 'utf-32' } },
    { name: 'csv-error-encoding-option-unknown', input: 'a\n', options: { encoding: 'nope' } },
    { name: 'csv-error-overflow-option', input: 'a\n', options: { sheetOverflow: 'many' } },
    { name: 'csv-error-sheet-state-option', input: 'a\n', options: { sheetState: 'hidden' } },
    { name: 'csv-error-sheet-state-visible-option', input: 'a\n', options: { sheetState: 'visible' } },
    { name: 'csv-error-sheet-state-bad-value-option', input: 'a\n', options: { sheetState: 'secret' } },
]

for (const sample of SAMPLES) {
    const csv = Buffer.concat([Buffer.from('name,qty\n', 'latin1'), Buffer.from(sample.bytes), Buffer.from(',12\n', 'latin1'), Buffer.from(sample.bytes), Buffer.from(',2021-03-15\n', 'latin1')])
    csvCases.push({ name: `csv-encoding-${sample.tag}`, input: csv, options: { encoding: sample.label } })
    csvCases.push({ name: `csv-encoding-alias-${sample.tag}`, input: csv, options: { encoding: ` ${sample.alias} ` } })
}
const wideCell = [0x93, 0xfa, 0x96, 0x7b, 0x8c, 0xea]
csvCases.push({ name: 'csv-encoding-shift-jis-large', input: Buffer.concat([Buffer.from('a,b\n'), Buffer.concat(Array.from({ length: 30000 }, () => Buffer.from([...wideCell, 0x2c, 0x37, 0x0a])))]), options: { encoding: 'shift_jis' } })
csvCases.push({ name: 'csv-encoding-gb18030-block-boundaries', input: Buffer.concat([Buffer.from('a,b\n'), Buffer.concat(Array.from({ length: 7000 }, () => Buffer.from([0x90, 0x30, 0x81, 0x30, 0xd6, 0xd0, 0x81, 0x30, 0x81, 0x30, 0x2c, 0x31, 0x0a])))]), options: { encoding: 'gb18030' } })
csvCases.push({ name: 'csv-encoding-euc-kr-quoted', input: Buffer.from([0x22, 0xc7, 0xd1, 0x0a, 0xb1, 0xdb, 0x22, 0x2c, 0x31, 0x0a]), options: { encoding: 'euc-kr' } })
csvCases.push({ name: 'csv-encoding-shift-jis-delimiter-auto', input: Buffer.concat([Buffer.from('a;b\n'), Buffer.from(wideCell), Buffer.from(';1\n')]), options: { encoding: 'shift_jis' } })
csvCases.push({ name: 'csv-encoding-shift-jis-invalid-bytes', input: Buffer.from([0x61, 0x2c, 0x62, 0x0a, 0x81, 0x20, 0x2c, 0xff, 0x41, 0x0a, 0x81]), options: { encoding: 'shift_jis' } })
csvCases.push({ name: 'csv-encoding-big5-invalid-bytes', input: Buffer.from([0x61, 0x2c, 0x62, 0x0a, 0x81, 0x40, 0x2c, 0xa4, 0x20, 0xfe, 0x0a]), options: { encoding: 'big5' } })
csvCases.push({ name: 'csv-encoding-gb18030-truncated-at-end', input: Buffer.from([0x61, 0x0a, 0x81, 0x30, 0x81]), options: { encoding: 'gb18030' } })
csvCases.push({ name: 'csv-encoding-euc-jp-truncated-at-end', input: Buffer.from([0x61, 0x0a, 0x8f, 0xb0]), options: { encoding: 'euc-jp' } })
csvCases.push({ name: 'csv-encoding-utf8-label-case', input: 'a,b\n1,é\n', options: { encoding: ' UTF-8 ' } })
csvCases.push({ name: 'csv-encoding-utf8-explicit-invalid', input: raw('a,b\n1,\xe9\xff\n'), options: { encoding: 'utf8' } })
csvCases.push({ name: 'csv-encoding-nul-stays', input: Buffer.from('a,b\n1,x\u0000y\n'), options: { encoding: 'windows-1251' } })

const jsonLines = [
    '{"id":1,"name":"Ann","ok":true,"score":1.5,"note":null}',
    '{"id":2,"name":"Bob \\"B\\"","ok":false,"score":-2e3,"note":"x"}',
    '{"id":3,"name":"=1+1","ok":true,"score":0.1,"note":"[{not json}]"}',
].join('\n')

const nestedLine = '{"a":{"b":1,"1":2,"a":3,"1":9,"0":[1.0,2e0,1e400,-0,1E+2,1.5e-7,12345678901234567890],"z":{}},"b":[],"c":[[],{},{"x":[true,false,null]}],"d":"s"}'

const jsonCases = [
    { name: 'json-array-basic', input: `[${jsonLines.split('\n').join(',\n')}]` },
    { name: 'json-array-compact', input: '[{"a":1},{"a":2},{"a":3}]' },
    { name: 'json-ndjson', input: jsonLines + '\n' },
    { name: 'json-ndjson-crlf-blank-lines', input: '{"a":1}\r\n\r\n{"a":2}\r\n\n{"a":3}' },
    { name: 'json-ndjson-no-newlines', input: '{"a":1}{"a":2}{"a":3}' },
    { name: 'json-ndjson-forced', input: jsonLines, options: { format: 'ndjson' } },
    { name: 'json-bom', input: Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('[{"a":"é"}]', 'utf8')]) },
    { name: 'json-numeric-keys', input: '[{"b":1,"2":2,"a":3,"1":4,"10":5,"01":6},{"b":7,"2":8,"a":9,"1":10,"10":11,"01":12}]' },
    { name: 'json-key-order-reordered-later-object', input: '[{"a":1,"b":2,"c":3},{"c":6,"a":4,"b":5},{"b":8}]' },
    { name: 'json-duplicate-keys-last-wins', input: '[{"a":1,"b":2,"a":3},{"a":4,"b":5}]' },
    { name: 'json-nested-canonical', input: `[${nestedLine}]` },
    { name: 'json-escapes', input: String.raw`[{"s":"tab\there é 😀 \/ \\ \" \u0001","kéy":"v","brace":"{[}]"}]` },
    { name: 'json-types-off-iso-strings', input: '[{"d":"2024-01-31","t":"2024-01-31 10:30:00","n":"12","z":"007"}]' },
    { name: 'json-types-on', input: '[{"d":"2024-01-31","t":"2024-01-31T10:30:00","n":"12","z":"007","big":"12345678901234","b":"TRUE"},{"d":"2024-02-01","t":"2024-02-01 11:00","n":"13.5","z":"008","big":"1","b":"x"}]', options: { types: true } },
    { name: 'json-types-on-text-first-string', input: '[{"d":"hello"},{"d":"2024-01-31"}]', options: { types: true } },
    { name: 'json-types-on-zone-dates', input: JSON.stringify(zoneDateTexts.map(text => ({ when: text, text: 'x' }))), options: { types: true } },
    { name: 'json-types-on-zone-date-first', input: JSON.stringify([{ when: '2026-12-05T14:30:00+05:30' }, { when: '2026-12-05T14:30:00Z' }, { when: '2026-12-05' }, { when: '2026-12-05T14:30:00+24:00' }]), options: { types: true } },
    { name: 'json-types-on-bad-offset-first', input: JSON.stringify([{ when: '2026-12-05T14:30:00+24:00' }, { when: '2026-12-05T14:30:00Z' }]), options: { types: true } },
    { name: 'json-types-off-zone-dates', input: JSON.stringify(zoneDateTexts.map(text => ({ when: text }))) },
    { name: 'json-error-sheet-state-option', input: '[{"a":1}]', options: { sheetState: 'hidden' } },
    { name: 'json-big-numbers', input: '[{"a":12345678901234567890,"b":1e21,"c":1e-7,"d":-0,"e":0.30000000000000004,"f":9007199254740993,"g":1E2}]' },
    { name: 'json-infinity-number', input: '[{"a":1e999,"b":1}]' },
    { name: 'json-extra-keys-error', input: '[{"a":1},{"a":2},{"a":3,"b":4}]' },
    { name: 'json-extra-keys-error-integer-key-first', input: '[{"a":1},{"z":1,"7":2,"3":3}]' },
    { name: 'json-extra-keys-ignore', input: '[{"a":1},{"a":2,"b":3},{"b":4}]', options: { extraKeys: 'ignore' } },
    { name: 'json-object-columns', input: '[{"a":1,"b":"x","c":"2024-01-31"},{"a":2,"b":"y","d":5}]', options: { objectColumns: [{ key: 'b', header: 'Bee' }, { key: 'a', type: 'number', format: '0.00' }, { key: 'c', type: 'date' }, { key: 'missing' }] } },
    { name: 'json-object-columns-list-formula', input: '[{"unit":"kg","status":"Open"}]', options: { objectColumns: [{ key: 'unit', listFormula: "=Units!$A$2:$A$4", listLastRow: 1000 }, { key: 'status', list: ['Open', 'Closed'], listLastRow: 50 }] } },
    { name: 'json-empty-input', input: '' },
    { name: 'json-empty-array', input: '[]' },
    { name: 'json-empty-array-spaces', input: '  [ ]  \n' },
    { name: 'json-overflow-newsheet', input: '[' + many(9, index => `{"id":${index},"v":"r${index}"}`).join(',') + ']', options: { maxRows: 4, sheetOverflow: 'newSheet' } },
    { name: 'json-overflow-error', input: '[' + many(9, index => `{"id":${index}}`).join(',') + ']', options: { maxRows: 4 } },
    { name: 'json-sheet-name', input: '[{"a":1}]', options: { sheetName: 'People' } },
    { name: 'json-invalid-utf8-sequences', input: raw(badNdjson(BAD_SEQUENCES)) },
    { name: 'json-invalid-utf8-array', input: raw('[' + BAD_SEQUENCES.slice(0, 20).map(sequence => `{"a":"x${sequence}y","b":"${sequence}"}`).join(',') + ']') },
    { name: 'json-invalid-utf8-key', input: raw('{"k\xE2\x82":1,"\xF0\x9F\x98":"v","\xED\xA0\x80":2}\n') },
    { name: 'json-invalid-utf8-before-escape', input: raw('{"a":"\xE2\x82\\n","b":"\xF0\x9F\x98\\u0041","c":"\xC3\\"","d":"\xE2\x82\\ud83d\\ude00"}\n') },
    { name: 'json-invalid-utf8-types-on', input: raw('{"d":"2024-01-31\xE2\x82","e":"2024-01-31"}\n{"d":"2024-01-31","e":"\xC3"}\n'), options: { types: true } },
    { name: 'json-invalid-utf8-width', input: raw(`{"a":"${'\xE2\x82'.repeat(60)}","b":"${'\xF0\x9F\x98'.repeat(30)}"}\n{"a":"${'z'.repeat(20)}","b":"1"}\n`) },
    ...boundaryCases('json', (position, bad, after) => '{"a":"' + pad(position - 6) + bad + after + '"}\n'),
    { name: 'json-error-bad-json-record-2', input: '[{"a":1},{"a":}]' },
    { name: 'json-error-bad-json-ndjson-3', input: '{"a":1}\n{"a":2}\n{"a":01}\n' },
    { name: 'json-error-trailing-comma-object', input: '[{"a":1,}]' },
    { name: 'json-error-bad-escape', input: '[{"a":"\\x"}]' },
    { name: 'json-error-control-char', input: '[{"a":"x\ty"}]' },
    { name: 'json-error-not-object', input: '[1,2]' },
    { name: 'json-error-nested-array-record', input: '[{"a":1},[1]]' },
    { name: 'json-error-array-forced-on-lines', input: '{"a":1}', options: { format: 'array' } },
    { name: 'json-error-lines-forced-on-array', input: '[{"a":1}]', options: { format: 'ndjson' } },
    { name: 'json-error-data-after-array', input: '[{"a":1}] x' },
    { name: 'json-error-missing-close', input: '[{"a":1},{"a":2}' },
    { name: 'json-error-open-only', input: '[' },
    { name: 'json-error-inside-record', input: '[{"a":1' },
    { name: 'json-error-missing-comma', input: '[{"a":1}{"a":2}]' },
    { name: 'json-error-trailing-comma-array', input: '[{"a":1},]' },
    { name: 'json-error-bad-bom', input: Buffer.from([0xef, 0xbb, 0x00, 0x7b, 0x7d]) },
    { name: 'json-error-first-empty-object', input: '[{}]' },
    { name: 'json-error-record-too-many-values', input: `{"a":[${','.repeat(1048576)}]}\n`, options: { format: 'ndjson' } },
    { name: 'json-error-depth-65', input: '[{"a":' + '['.repeat(64) + ']'.repeat(64) + '}]' },
    { name: 'json-depth-64-ok', input: '[{"a":' + '['.repeat(63) + ']'.repeat(63) + '}]' },
    { name: 'json-error-record-too-large', input: `[{"a":"${'x'.repeat(100)}"}]`, options: { maxRecordBytes: 50 } },
    { name: 'json-record-exact-size-ok', input: '[{"a":"xx"}]', options: { maxRecordBytes: 10 } },
    { name: 'json-error-record-size-counts-bytes', input: '[{"a":"éééééé"}]', options: { maxRecordBytes: 14 } },
    { name: 'json-error-format-option', input: '[]', options: { format: 'xml' } },
    { name: 'json-error-extra-keys-option', input: '[]', options: { extraKeys: 'warn' } },
    { name: 'json-error-max-record-option', input: '[]', options: { maxRecordBytes: 1 } },
    { name: 'json-error-too-many-columns', input: '[{' + many(16385, index => `"k${index}":1`).join(',') + '}]' },
]

const sheetsFile = await xlsxFile([{ name: 'Data', rows: MIXED_ROWS }])
const multiSheet = await xlsxFile([
    { name: 'First', rows: [['a', 'b'], [1, 2]] },
    { name: 'Second', rows: [['x', 'y'], ['p', 'q'], ['r', 's']] },
    { name: '2024', rows: [['n'], [9]] },
    { name: 'Empty', rows: [] },
])
const raggedFile = await xlsxFile([{ name: 'Data', rows: [['h1', 'h2', 'h3'], ['a'], [], ['b', 'c', 'd', 'e'], [null, null, 'x'], ['only']] }])
const gapFile = rawXlsx('<row r="1"><c r="A1" t="inlineStr"><is><t>h</t></is></c></row><row r="4"><c r="A4"><v>4</v></c></row><row r="6"><c r="B6"><v>6</v></c></row>')
const infinityFile = rawXlsx('<row r="1"><c r="A1" t="inlineStr"><is><t>h</t></is></c></row><row r="2"><c r="A2"><v>1e999</v></c></row>')
const headerFile = await xlsxFile([{ name: 'Data', rows: [
    [2024, 10, 'b', 'a', 'b', '', null, true, date('2024-05-06T00:00:00Z')],
    ['v1', 'v2', 'v3', 'v4', 'v5', 'v6', 'v7', 'v8', 'v9'],
    [null, null, null, null, null, null, null, null, null],
    [1, 2, 3, 4, 5, 6, 7, 8, 9],
] }])
const lateHeaderFile = await xlsxFile([{ name: 'Data', rows: [['title'], [], ['k', 'v'], ['a', 1], ['b', 2]] }])
const specialFile = await xlsxFile([{ name: 'Data', rows: [
    ['text'],
    ['quote " backslash \\ slash /'],
    ['ctrl \u0001 \u001f del \u007f'],
    ['sep    '],
    ['emoji 😀 é 漢'],
    ['nl\nline\r\ncr'],
    ['</script> <b> & \''],
    [0.1 + 0.2],
    [1e21],
    [1e-7],
    [-0],
    [123456789012345680000],
    [5e-324],
    [1.7976931348623157e308],
] }])
const dateFile = await xlsxFile([{ name: 'Data', rows: [
    ['when'],
    [date('2024-01-31T00:00:00Z')],
    [date('2024-01-31T00:00:00.001Z')],
    [date('2024-01-31T12:30:45Z')],
    [date('2024-01-31T12:30:45.120Z')],
    [date('1900-03-01T00:00:00Z')],
    [date('2999-12-31T23:59:59.999Z')],
] }])
const emptySheetFile = await xlsxFile([{ name: 'Data', rows: [] }])
const singleEmptyFile = await xlsxFile([{ name: 'Data', rows: [[''], ['x'], ['']] }])

const csvOut = (name, file, options) => ({ name, kind: 'xlsxToCsv', input: file, options: { dateTimeZone: 'utc', ...options } })
const jsonOut = (name, file, options) => ({ name, kind: 'xlsxToJson', input: file, options: { dateTimeZone: 'utc', ...options } })

const textCases = [
    csvOut('xlsx-csv-default', sheetsFile),
    csvOut('xlsx-csv-semicolon-lf-bom', sheetsFile, { delimiter: ';', eol: '\n', bom: true }),
    csvOut('xlsx-csv-tab', sheetsFile, { delimiter: '\t' }),
    csvOut('xlsx-csv-pipe-escape-formulas', sheetsFile, { delimiter: '|', escapeFormulas: true }),
    csvOut('xlsx-csv-escape-formulas-comma', sheetsFile, { escapeFormulas: true }),
    csvOut('xlsx-csv-serial-dates', sheetsFile, { dates: false }),
    csvOut('xlsx-csv-sheet-by-name', multiSheet, { sheet: 'Second' }),
    csvOut('xlsx-csv-sheet-by-index', multiSheet, { sheet: 1 }),
    csvOut('xlsx-csv-sheet-digit-name', multiSheet, { sheet: '2024' }),
    csvOut('xlsx-csv-empty-sheet', multiSheet, { sheet: 'Empty' }),
    csvOut('xlsx-csv-empty-workbook', emptySheetFile),
    csvOut('xlsx-csv-single-empty-cell-rows', singleEmptyFile),
    csvOut('xlsx-csv-ragged', raggedFile),
    csvOut('xlsx-csv-blank-rows', gapFile, { blankRows: true }),
    csvOut('xlsx-csv-gaps-skipped', gapFile),
    csvOut('xlsx-csv-special', specialFile),
    csvOut('xlsx-csv-dates', dateFile),
    csvOut('xlsx-csv-infinity', infinityFile),
    csvOut('xlsx-csv-quoted-delimiter-char', sheetsFile, { delimiter: '§' }),
    csvOut('xlsx-csv-error-unknown-sheet', multiSheet, { sheet: 'Nope' }),
    csvOut('xlsx-csv-error-bad-sheet-index', multiSheet, { sheet: 9 }),
    csvOut('xlsx-csv-error-delimiter-too-long', sheetsFile, { delimiter: ',,' }),
    csvOut('xlsx-csv-error-delimiter-quote', sheetsFile, { delimiter: '"' }),
    csvOut('xlsx-csv-error-delimiter-lf', sheetsFile, { delimiter: '\n' }),
    csvOut('xlsx-csv-error-eol', sheetsFile, { eol: '\r' }),
    csvOut('xlsx-csv-error-budget', sheetsFile, { maxUncompressedBytes: 300 }),
    csvOut('xlsx-csv-budget-ok', sheetsFile, { maxUncompressedBytes: 1000000 }),
    jsonOut('xlsx-json-default', sheetsFile),
    jsonOut('xlsx-json-ndjson', sheetsFile, { format: 'ndjson' }),
    jsonOut('xlsx-json-arrays', sheetsFile, { rows: 'arrays' }),
    jsonOut('xlsx-json-arrays-ndjson', sheetsFile, { rows: 'arrays', format: 'ndjson' }),
    jsonOut('xlsx-json-serial-dates', sheetsFile, { dates: false }),
    jsonOut('xlsx-json-header-keys', headerFile),
    jsonOut('xlsx-json-header-keys-ndjson', headerFile, { format: 'ndjson' }),
    jsonOut('xlsx-json-header-row', lateHeaderFile, { headerRow: 3 }),
    jsonOut('xlsx-json-header-row-first-nonempty', lateHeaderFile),
    jsonOut('xlsx-json-ragged', raggedFile),
    jsonOut('xlsx-json-ragged-arrays', raggedFile, { rows: 'arrays' }),
    jsonOut('xlsx-json-blank-rows-arrays', gapFile, { rows: 'arrays', blankRows: true }),
    jsonOut('xlsx-json-no-data-rows', multiSheet, { sheet: 'Second', headerRow: 1 }),
    jsonOut('xlsx-json-header-only-ndjson', emptySheetFile, { format: 'ndjson' }),
    jsonOut('xlsx-json-empty-sheet', multiSheet, { sheet: 'Empty' }),
    jsonOut('xlsx-json-empty-workbook-ndjson', emptySheetFile, { format: 'ndjson' }),
    jsonOut('xlsx-json-special', specialFile, { rows: 'arrays' }),
    jsonOut('xlsx-json-dates', dateFile),
    jsonOut('xlsx-json-sheet-by-name', multiSheet, { sheet: 'Second' }),
    jsonOut('xlsx-json-error-infinity', infinityFile),
    jsonOut('xlsx-json-error-infinity-arrays', infinityFile, { rows: 'arrays' }),
    jsonOut('xlsx-json-error-header-row-empty', gapFile, { headerRow: 2 }),
    jsonOut('xlsx-json-error-format', sheetsFile, { format: 'xml' }),
    jsonOut('xlsx-json-error-rows', sheetsFile, { rows: 'both' }),
    jsonOut('xlsx-json-error-unknown-sheet', multiSheet, { sheet: 'Nope' }),
]

const excelFile = readFileSync(join(npmReadFixtures, 'excel.xls'))
const sheetjsFile = readFileSync(join(npmReadFixtures, 'sheetjs.xls'))
const emptyNameFile = readFileSync(join(npmFuzzFixtures, 'empty-sheet-name.xls'))
const xlsOf = (records, spec = {}) => buildXls({ sheets: [{ name: 'Source', records }], ...spec })
const twoSheetXls = buildXls({ sheets: [{ name: 'One', records: [cell.number(0, 0, 1)] }, { name: 'Two', records: [cell.number(0, 0, 2)] }] })
const tenRowsXls = xlsOf(many(10, index => cell.number(index, 0, index)))
const valuesXls = xlsOf([
    cell.label(0, 0, 'id'), cell.label(0, 1, 'value'),
    cell.number(1, 0, 1), cell.label(1, 1, 'text'), cell.number(1, 2, 44270, 1), cell.boolErr(1, 3, 1, false), cell.boolErr(1, 4, 7, true),
], { xfFormats: [0, 14] })
const gapXls = xlsOf([cell.label(0, 0, 'h'), cell.number(3, 0, 4)])
const blankRowsXls = xlsOf([cell.label(0, 0, 'h'), cell.number(3, 0, 4), cell.number(5, 1, 6)])
const textXls = xlsOf([cell.label(0, 0, 'id'), cell.label(0, 1, 'name'), cell.number(1, 0, 1), cell.label(1, 1, 'a,b'), cell.number(2, 0, 2), cell.label(2, 1, 'say "hi"')])

const xlsToXlsxCases = [
    { name: 'xls-xlsx-copy-values', kind: 'xlsToXlsx', input: valuesXls, options: { dateTimeZone: 'utc' } },
    { name: 'xls-xlsx-row-gap', kind: 'xlsToXlsx', input: gapXls, options: {} },
    { name: 'xls-xlsx-sheet-by-name', kind: 'xlsToXlsx', input: twoSheetXls, options: { sheet: 'Two', header: false } },
    { name: 'xls-xlsx-sheet-by-index-renamed', kind: 'xlsToXlsx', input: twoSheetXls, options: { sheet: 1, sheetName: 'Renamed' } },
    { name: 'xls-xlsx-error-unknown-sheet', kind: 'xlsToXlsx', input: twoSheetXls, options: { sheet: 'None' } },
    { name: 'xls-xlsx-error-sheet-state', kind: 'xlsToXlsx', input: twoSheetXls, options: { sheetState: 'veryHidden' } },
    { name: 'xls-xlsx-early-date-and-time-as-text', kind: 'xlsToXlsx', input: xlsOf([cell.number(0, 0, 0.5, 1), cell.number(0, 1, 30, 1), cell.number(0, 2, 61, 1)], { xfFormats: [0, 14] }), options: { dateTimeZone: 'utc', header: false } },
    { name: 'xls-xlsx-overflow-newsheet', kind: 'xlsToXlsx', input: tenRowsXls, options: { maxRows: 4, sheetOverflow: 'newSheet' } },
    { name: 'xls-xlsx-gap-newsheet', kind: 'xlsToXlsx', input: xlsOf([cell.number(0, 0, 1), cell.number(65535, 0, 2)]), options: { maxRows: 2, sheetOverflow: 'newSheet' } },
    { name: 'xls-xlsx-error-max-text-chars', kind: 'xlsToXlsx', input: xlsOf(many(200, index => cell.labelSst(index, 0, 0)), { sst: sstRecords(['a'.repeat(32767)]) }), options: { maxTextChars: 1000000 } },
    { name: 'xls-csv-error-max-text-chars', kind: 'xlsxToCsv', input: xlsOf(many(200, index => cell.labelSst(index, 0, 0)), { sst: sstRecords(['a'.repeat(32767)]) }), inputName: 'input.xls', options: { maxTextChars: 1000000 } },
    { name: 'xls-xlsx-error-overflow', kind: 'xlsToXlsx', input: tenRowsXls, options: { maxRows: 4 } },
    { name: 'xls-xlsx-sparse', kind: 'xlsToXlsx', input: xlsOf([cell.label(0, 0, 'h'), cell.number(0, 99, 1), cell.number(19999, 99, 2), cell.number(30000, 0, 3), cell.label(30001, 50, 'end')]), options: {} },
    { name: 'xls-xlsx-excel-data-sheet', kind: 'xlsToXlsx', input: excelFile, source: EXCEL_SOURCE, options: { sheet: 'Data', dateTimeZone: 'utc' } },
    { name: 'xls-xlsx-sheetjs', kind: 'xlsToXlsx', input: sheetjsFile, options: { dateTimeZone: 'utc' } },
    { name: 'xls-xlsx-error-empty-sheet-name', kind: 'xlsToXlsx', input: emptyNameFile, options: {} },
    { name: 'xls-xlsx-empty-sheet-name-renamed', kind: 'xlsToXlsx', input: emptyNameFile, options: { sheetName: 'Renamed' } },
    { name: 'xls-xlsx-error-html-input', kind: 'xlsToXlsx', input: Buffer.from('<html></html>'), options: {} },
    { name: 'xls-xlsx-error-max-source-bytes', kind: 'xlsToXlsx', input: valuesXls, options: { maxSourceBytes: valuesXls.length - 1 } },
    { name: 'xls-xlsx-from-xlsx-sheet-second', kind: 'xlsToXlsx', input: multiSheet, options: { sheet: 'Second' } },
]

const xlsText = (kind, prefix, label, input, options, extra = {}) => ({ name: `${prefix}-${label}`, kind, input, inputName: 'input.xls', options: { dateTimeZone: 'utc', ...options }, ...extra })
const excelText = { source: EXCEL_SOURCE }
const xlsTextCases = []
for (const [kind, prefix] of [['xlsxToCsv', 'xls-csv'], ['xlsxToJson', 'xls-json']]) {
    xlsTextCases.push(xlsText(kind, prefix, 'sheetjs-default', sheetjsFile, {}))
    xlsTextCases.push(xlsText(kind, prefix, 'sheetjs-serial-dates', sheetjsFile, { dates: false }))
    xlsTextCases.push(xlsText(kind, prefix, 'excel-hidden-sheet', excelFile, { sheet: 'Hidden' }, excelText))
    xlsTextCases.push(xlsText(kind, prefix, 'error-excel-chart-sheet', excelFile, { sheet: 'ChartSheet' }, excelText))
    xlsTextCases.push(xlsText(kind, prefix, 'blank-rows', blankRowsXls, { blankRows: true }))
    xlsTextCases.push(xlsText(kind, prefix, 'quoted-text', textXls, {}))
}
xlsTextCases.push(xlsText('xlsxToJson', 'xls-json', 'arrays', textXls, { rows: 'arrays' }))
xlsTextCases.push(xlsText('xlsxToJson', 'xls-json', 'arrays-ndjson', sheetjsFile, { rows: 'arrays', format: 'ndjson' }))

const npmTextFixtures = join(npmReadFixtures, 'text')
const htmlText = Buffer.from('<html><body><table><tr><th>id</th><th>name</th><th>when</th><th>flag</th></tr><tr><td>1</td><td>caf\u00e9, "x"</td><td>2021-03-15</td><td>TRUE</td></tr><tr><td>007</td><td>a<br>b</td><td>15/03/2021</td><td>1,234.5</td></tr></table><table><tr><td>second</td></tr></table></body></html>')
const smlText = readFileSync(join(npmTextFixtures, 'spreadsheetml-hand.xml'))
const tsvText = readFileSync(join(npmTextFixtures, 'excel-tab.txt'))
const utf16Text = readFileSync(join(npmTextFixtures, 'utf16le-bom.xls'))
const sapText = readFileSync(join(npmTextFixtures, 'sap-export.xls'))
const bankText = readFileSync(join(npmTextFixtures, 'bank-statement-1252.xls'))
const textInputs = [['html', htmlText], ['sml', smlText], ['tsv', tsvText], ['utf16', utf16Text], ['sap', sapText], ['bank', bankText]]
const textFormatCases = []
for (const [label, input] of textInputs) {
    textFormatCases.push({ name: `text-${label}-xlsx`, kind: 'xlsToXlsx', input, options: { dateTimeZone: 'utc' } })
    textFormatCases.push(xlsText('xlsxToCsv', 'text-csv', label, input, {}))
    textFormatCases.push(xlsText('xlsxToJson', 'text-json', label, input, {}))
}
textFormatCases.push({ name: 'text-html-xlsx-no-types', kind: 'xlsToXlsx', input: htmlText, options: { dateTimeZone: 'utc', types: false } })
textFormatCases.push({ name: 'text-html-xlsx-second-table', kind: 'xlsToXlsx', input: htmlText, options: { sheet: 'Table2' } })
textFormatCases.push({ name: 'text-sml-xlsx-serial-dates', kind: 'xlsToXlsx', input: smlText, options: { dates: false, dateTimeZone: 'utc' } })
textFormatCases.push(xlsText('xlsxToCsv', 'text-csv', 'html-no-types', htmlText, { types: false }))
textFormatCases.push(xlsText('xlsxToJson', 'text-json', 'html-no-types', htmlText, { types: false }))
textFormatCases.push(xlsText('xlsxToJson', 'text-json', 'html-arrays-second-table', htmlText, { rows: 'arrays', sheet: 'Table2' }))
textFormatCases.push(xlsText('xlsxToCsv', 'text-csv', 'error-max-cells', htmlText, { maxCells: 3 }))
textFormatCases.push(xlsText('xlsxToJson', 'text-json', 'error-max-cells', tsvText, { maxCells: 3 }))
textFormatCases.push({ name: 'text-xlsx-error-max-cells', kind: 'xlsToXlsx', input: smlText, options: { maxCells: 3 } })
textFormatCases.push({ name: 'text-xlsx-error-frames', kind: 'xlsToXlsx', input: readFileSync(join(npmTextFixtures, 'excel-web', 'excel-web.htm')), options: {} })
textFormatCases.push({ name: 'text-xlsx-error-csv-text', kind: 'xlsToXlsx', input: Buffer.from('a,b\n1,2\n'), options: {} })

for (const sample of SAMPLES.slice(0, 6)) {
    const html = Buffer.concat([Buffer.from('<table><tr><th>name</th><th>qty</th></tr><tr><td>'), Buffer.from(sample.bytes), Buffer.from('</td><td>12</td></tr></table>')])
    const tsv = Buffer.concat([Buffer.from('name\tqty\n'), Buffer.from(sample.bytes), Buffer.from('\t12\n')])
    textFormatCases.push({ name: `text-html-${sample.tag}-xlsx`, kind: 'xlsToXlsx', input: html, options: { dateTimeZone: 'utc', encoding: sample.label } })
    textFormatCases.push(xlsText('xlsxToCsv', 'text-csv', `html-${sample.tag}`, html, { encoding: sample.label }))
    textFormatCases.push(xlsText('xlsxToJson', 'text-json', `tsv-${sample.tag}`, tsv, { encoding: sample.label }))
}
textFormatCases.push({ name: 'text-xlsx-error-encoding-option', kind: 'xlsToXlsx', input: htmlText, options: { encoding: 'iso-2022-jp' } })
textFormatCases.push(xlsText('xlsxToCsv', 'text-csv', 'error-encoding-option', htmlText, { encoding: 'nope' }))

const allCases = []
for (const entry of csvCases) allCases.push({ kind: 'csvToXlsx', ...entry })
for (const entry of jsonCases) allCases.push({ kind: 'jsonToXlsx', ...entry })
for (const entry of textCases) allCases.push(entry)
for (const entry of xlsToXlsxCases) allCases.push(entry)
for (const entry of xlsTextCases) allCases.push(entry)
for (const entry of textFormatCases) allCases.push(entry)

const runners = {
    csvToXlsx: (input, destination, options) => csvToXlsx(input, destination, options),
    jsonToXlsx: (input, destination, options) => jsonToXlsx(input, destination, options),
    xlsxToCsv: (input, destination, options) => xlsxToCsv(input, destination, options),
    xlsxToJson: (input, destination, options) => xlsxToJson(input, destination, options),
    xlsToXlsx: (input, destination, options) => xlsToXlsx(input, destination, options),
}

function errorSummary(error) {
    const summary = { name: error.name }
    if (error.code !== undefined) summary.code = error.code
    if (error.record !== undefined) summary.record = error.record
    return summary
}

function writeParts(directory, bytes) {
    const parts = unzipSync(new Uint8Array(bytes))
    for (const [path, content] of Object.entries(parts)) {
        const target = join(directory, path)
        mkdirSync(dirname(target), { recursive: true })
        writeFileSync(target, content)
    }
}

rmSync(root, { recursive: true, force: true })
mkdirSync(root, { recursive: true })
const seen = new Set()
for (const entry of allCases) {
    if (seen.has(entry.name)) throw new Error(`Duplicate case ${entry.name}`)
    seen.add(entry.name)
    const directory = join(root, entry.name)
    mkdirSync(directory, { recursive: true })
    const input = typeof entry.input === 'string' ? Buffer.from(entry.input, 'utf8') : entry.input
    const toXlsx = entry.kind === 'csvToXlsx' || entry.kind === 'jsonToXlsx' || entry.kind === 'xlsToXlsx'
    const inputName = entry.inputName ?? (toXlsx ? 'input.bin' : 'input.xlsx')
    if (entry.source === undefined) writeFileSync(join(directory, inputName), input)
    const description = { kind: entry.kind, input: inputName }
    if (entry.source !== undefined) description.source = entry.source
    description.options = entry.options ?? {}
    const output = collector()
    try {
        await runners[entry.kind](input, output.stream, entry.options ?? {})
        await new Promise(resolve => output.stream.end(resolve))
        if (toXlsx) {
            description.output = 'xlsx'
            writeParts(join(directory, 'expected'), output.bytes())
        } else {
            description.output = 'text'
            writeFileSync(join(directory, 'expected.out'), output.bytes())
        }
    } catch (error) {
        description.output = 'error'
        description.error = errorSummary(error)
        if (toXlsx && !output.stream.destroyed) output.stream.destroy()
    }
    writeFileSync(join(directory, 'case.json'), JSON.stringify(description, null, 2) + '\n')
    console.log(entry.name, description.output === 'error' ? `${description.error.name} ${description.error.code ?? ''} ${description.error.record ?? ''}` : 'ok')
}
