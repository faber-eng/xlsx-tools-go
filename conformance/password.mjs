import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const readRoot = join(here, '..', 'testdata', 'read')
const source = process.env.XLSX_TOOLS_PACKAGE ? pathToFileURL(process.env.XLSX_TOOLS_PACKAGE).href : '@faber-eng/xlsx-tools'
const npm = await import(source)
const { openWorkbook } = npm.default ?? npm

const office = 'p\u00e4ss \u20ac'
const fixtures = [
    ['xls/files/excel-password.xls', 'secret', 'Secret'],
    ['xls/files/excel-password.xlsx', 'secret', 'Secret'],
    ['password/excel-structure.xls', undefined, 'another password'],
    ['password/excel-structure.xlsx', undefined, 'another password'],
    ['password/libreoffice-password.xls', office, 'pass'],
    ['password/libreoffice-password.xlsx', office, 'pass'],
]

function encodeValue(value) {
    return value instanceof Date ? { date: value.toISOString() } : value
}

async function resultOf(file, password) {
    let workbook
    try {
        workbook = await openWorkbook(join(readRoot, file), password === undefined ? {} : { password })
    } catch (error) {
        return { code: error.code, message: error.message }
    }
    const sheets = []
    for (const sheet of workbook.sheets) {
        const rows = []
        for await (const row of workbook.rows(sheet.index, { dateTimeZone: 'utc' })) rows.push({ number: row.number, values: row.values.map(encodeValue) })
        sheets.push({ name: sheet.name, state: sheet.state, rows })
    }
    const format = workbook.format
    await workbook.close()
    return { format, sheets }
}

const cases = []
for (const [file, right, wrong] of fixtures) {
    for (const password of new Set([undefined, right, wrong])) {
        cases.push({ file, password: password ?? '', result: await resultOf(file, password) })
    }
}
writeFileSync(join(readRoot, 'password', 'expected.json'), JSON.stringify(cases) + '\n')

for (const name of ['bad-filepass.xls', 'bad-encrypted-package.xls']) {
    const { code } = await resultOf(`xls/files/${name}`)
    mkdirSync(join(readRoot, 'xls', 'expected'), { recursive: true })
    writeFileSync(join(readRoot, 'xls', 'expected', `${name}.json`), JSON.stringify({ openError: code }) + '\n')
}

const { code, message } = await resultOf('ods/files/error-encrypted.ods')
writeFileSync(join(readRoot, 'ods', 'expected', 'error-encrypted.ods.json'), JSON.stringify({ openError: { code, message } }) + '\n')
