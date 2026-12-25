import { mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

process.env.TZ = 'Etc/GMT-7'
if (new Date(2026, 0, 1).getTimezoneOffset() !== -420) throw new Error('the time zone is not UTC+7')

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'read', 'ods')
const filesRoot = join(root, 'files')
const expectedRoot = join(root, 'expected')
const source = process.env.XLSX_TOOLS_PACKAGE ? pathToFileURL(process.env.XLSX_TOOLS_PACKAGE).href : '@faber-eng/xlsx-tools'
const npm = await import(source)
const { openWorkbook } = npm.default ?? npm

const modes = [
    { name: 'default', options: {} },
    { name: 'serial', options: { dates: false } },
    { name: 'utc', options: { dateTimeZone: 'utc' } },
    { name: 'blank', options: { blankRows: true } },
    { name: 'formulas', options: { formulas: true } },
]

function encodeValue(value) {
    if (value === null) return null
    if (value instanceof Date) return { date: value.toISOString() }
    if (typeof value === 'number' && !Number.isFinite(value)) return { number: String(value) }
    return value
}

const encodeError = error => ({ code: error.code ?? error.name, message: error.message })

async function collect(workbook, sheet, options, shape) {
    const rows = []
    try {
        if (shape === 'rows') {
            for await (const row of workbook.rows(sheet, options)) rows.push({ number: row.number, values: row.values.map(encodeValue) })
        } else {
            for await (const object of workbook.objects(sheet, options)) {
                rows.push(Object.keys(object).sort().map(key => [key, encodeValue(object[key])]))
            }
        }
    } catch (error) {
        return { rows, error: encodeError(error) }
    }
    return { rows }
}

async function expectedFor(file, limits) {
    const open = () => openWorkbook(file, limits)
    let workbook
    try {
        workbook = await open()
    } catch (error) {
        return { openError: encodeError(error) }
    }
    const sheets = workbook.sheets.map(sheet => ({ name: sheet.name, index: sheet.index, state: sheet.state, type: sheet.type }))
    await workbook.close()
    const reads = []
    for (const sheet of sheets) {
        for (const mode of [...modes, { name: 'objects', options: {} }]) {
            const fresh = await open()
            try {
                const read = await collect(fresh, sheet.index, mode.options, mode.name === 'objects' ? 'objects' : 'rows')
                reads.push({ sheet: sheet.index, mode: mode.name, ...read })
            } finally {
                await fresh.close()
            }
        }
    }
    return { sheets, reads }
}

rmSync(expectedRoot, { recursive: true, force: true })
mkdirSync(expectedRoot, { recursive: true })
const files = [filesRoot, root].flatMap(folder => readdirSync(folder).filter(name => name.endsWith('.ods')).map(name => [folder, name]))
for (const [folder, name] of files.sort((left, right) => left[1].localeCompare(right[1]))) {
    const limits = name.startsWith('limit-') ? Object.fromEntries([name.slice(6, -4).split('-')].map(([key, value]) => [key, Number(value)])) : undefined
    const result = await expectedFor(join(folder, name), limits)
    writeFileSync(join(expectedRoot, `${name}.json`), JSON.stringify(limits === undefined ? result : { ...result, options: limits }) + '\n')
    const failed = result.openError?.code ?? (result.reads.find(read => read.error)?.error.code || 'ok')
    console.log(name, failed)
}
