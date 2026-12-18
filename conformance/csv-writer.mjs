import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'csvwriter')
const source = process.env.XLSX_TOOLS_PACKAGE ? pathToFileURL(process.env.XLSX_TOOLS_PACKAGE).href : '@faber-eng/xlsx-tools'
const npm = await import(source)
const { createCsvWriter } = npm.default ?? npm

const text = value => ({ t: 'text', v: value })
const number = value => ({ t: 'number', v: value })
const bool = value => ({ t: 'bool', v: value })
const date = value => ({ t: 'date', v: value })
const empty = { t: 'empty' }

const kinds = [
    [text('text'), text('a "quoted", text'), text('line\nbreak'), text(' padded '), text('trailing '), text('')],
    [number(0), number(-0.5), number(12), number(99999999999), number(1.5e-7), number(1e21), number(123456789.123456)],
    [number(0.1 + 0.2), number(1e300), number(5e-324), number(9007199254740993), number(-1234.5), number(100)],
    [number('NaN'), number('Infinity'), number('-Infinity')],
    [bool(true), bool(false)],
    [date('2024-01-05T00:00:00.000Z'), date('2024-01-05T13:04:05.000Z'), date('2024-01-05T13:04:05.120Z'), date('2024-01-05T00:00:00.001Z')],
    [date('1999-12-31T23:59:59.999Z'), date('2000-02-29T00:00:00.000Z'), date('0999-06-07T08:09:10.000Z')],
    [empty, text('end'), empty],
]

const formulas = [
    [text('=1+1'), text('+1'), text('-1'), text('@sum'), text('\tx'), text('\rx'), text('ok'), text('a=b'), text(''), number(-5), number(5), bool(true), empty],
    [text('=HYPERLINK("http://x","y")'), text('-x,y'), text('@"q"'), text(' =lead'), text('=')],
]

const quoting = [
    [text('plain'), text('with,comma'), text('with "quote"'), text('line\nbreak'), text('carriage\rreturn'), text('crlf\r\nbreak'), text(' lead'), text('trail '), text(''), text('a b')],
    [text('')],
    [],
    [empty],
    [text(''), text('')],
    [text('""'), text('"'), text(',')],
    [text('unicode é ü 漢字 😀'), text('tab\there'), text('semi;colon'), text('pipe|bar')],
]

const header = [[text('id'), text('name'), text('amount')], [number(1), text('Ann'), number(12.5)], [number(2), text('Bob'), number(-3)]]

const sequence = count => ({ sequence: count })

const cases = [
    { name: 'defaults', rows: header },
    { name: 'empty-file', rows: [] },
    { name: 'empty-file-no-bom', rows: [], options: { bom: false } },
    { name: 'no-bom', rows: header, options: { bom: false } },
    { name: 'delimiter-semicolon', rows: [...header, [text('a;b'), text('c,d'), number(1)]], options: { delimiter: ';' } },
    { name: 'delimiter-tab', rows: [...header, [text('a\tb'), text('c,d'), number(1)]], options: { delimiter: '\t' } },
    { name: 'delimiter-pipe', rows: [...header, [text('a|b'), text('c'), number(1)]], options: { delimiter: '|' } },
    { name: 'delimiter-non-ascii', rows: [...header, [text('a§b'), text('c'), number(1)]], options: { delimiter: '§' } },
    { name: 'delimiter-dot-quotes-numbers', rows: [[number(1.5), text('a.b'), number(2), date('2024-01-05T13:04:05.120Z')]], options: { delimiter: '.' } },
    { name: 'delimiter-minus', rows: [[number(-5), text('-x'), text('a-b')]], options: { delimiter: '-' } },
    { name: 'delimiter-space', rows: [[text('a b'), text(' lead'), number(1)]], options: { delimiter: ' ' } },
    { name: 'line-ending-lf', rows: [...header, [text('line\r\nbreak'), text('x'), number(1)]], options: { lineEnding: '\n' } },
    { name: 'line-ending-crlf', rows: header, options: { lineEnding: '\r\n' } },
    { name: 'all-options', rows: [...header, [text('=a;b'), text('c'), number(1)]], options: { delimiter: ';', bom: false, lineEnding: '\n', escapeFormulas: false } },
    { name: 'quoting', rows: quoting, options: { bom: false } },
    { name: 'quoting-with-bom', rows: quoting },
    { name: 'formula-escape-default', rows: formulas },
    { name: 'formula-escape-off', rows: formulas, options: { escapeFormulas: false } },
    { name: 'formula-escape-semicolon', rows: formulas, options: { delimiter: ';' } },
    { name: 'value-kinds', rows: kinds, options: { escapeFormulas: false } },
    { name: 'value-kinds-escape', rows: kinds },
    { name: 'value-kinds-lf-semicolon', rows: kinds, options: { delimiter: ';', lineEnding: '\n' } },
    { name: 'dates-utc', rows: kinds.slice(5, 7), options: { dateTimeZone: 'utc' } },
    { name: 'wide-row-limit', rows: [sequence(16384)], options: { bom: false } },
    { name: 'wide-row-too-many-error', rows: [[text('a')], sequence(16385)] },
    { name: 'long-field', rows: [[{ t: 'text', repeat: 'a', count: 100000 }, text('b')]], options: { bom: false } },
    { name: 'many-rows', rows: [{ many: 2000 }], options: {} },
]

function cellValue(cell) {
    switch (cell.t) {
        case 'text':
            return cell.repeat === undefined ? cell.v : cell.repeat.repeat(cell.count)
        case 'number':
            if (cell.v === 'NaN') return NaN
            if (cell.v === 'Infinity') return Infinity
            if (cell.v === '-Infinity') return -Infinity
            return cell.v
        case 'bool':
            return cell.v
        case 'date':
            return new Date(cell.v)
        default:
            return null
    }
}

function rowValues(row, rowIndex) {
    if (Array.isArray(row)) return row.map(cellValue)
    const values = []
    for (let index = 0; index < row.sequence; index++) values.push(index)
    return values
}

function expandedRows(rows) {
    const result = []
    for (const row of rows) {
        if (row.many === undefined) {
            result.push(row)
            continue
        }
        for (let index = 0; index < row.many; index++) result.push([number(index), text(`Customer ${index}, "x"`), number(index * 13.37), bool(index % 2 === 0), empty])
    }
    return result
}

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

rmSync(root, { recursive: true, force: true })
mkdirSync(root, { recursive: true })

let count = 0
for (const entry of cases) {
    const output = collector()
    const options = { dateTimeZone: 'utc', ...entry.options }
    const writer = createCsvWriter(output.stream, options)
    const rows = expandedRows(entry.rows)
    const description = { options: entry.options ?? {}, rows: entry.rows }
    let error
    try {
        for (let index = 0; index < rows.length; index++) await writer.addRow(rowValues(rows[index], index))
        const result = await writer.end()
        description.result = result
    } catch (failure) {
        error = { code: failure.code, record: failure.record, message: failure.message }
    }
    const directory = join(root, entry.name)
    mkdirSync(directory, { recursive: true })
    if (error) description.error = error
    else writeFileSync(join(directory, 'expected.csv'), output.bytes())
    writeFileSync(join(directory, 'case.json'), JSON.stringify(description, null, 2) + '\n')
    count++
}
console.log(`wrote ${count} cases to ${root}`)
