import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

if (!process.env.XLSX_TOOLS_PACKAGE) throw new Error('Set XLSX_TOOLS_PACKAGE to dist/index.js of an npm checkout that writes files with a password.')

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'write-password')
const require = createRequire(import.meta.url)
const packagePath = process.env.XLSX_TOOLS_PACKAGE
const npm = require(packagePath)

function inside(file) {
    return require(join(dirname(packagePath), 'src', file))
}

async function sheetsOf(file, password) {
    const workbook = await npm.openWorkbook(file, { password })
    const sheets = []
    for (const sheet of workbook.sheets) {
        const rows = []
        for await (const row of workbook.rows(sheet.index)) rows.push(row.values)
        sheets.push({ name: sheet.name, rows })
    }
    await workbook.close()
    return sheets
}

async function openFiles(folder) {
    const files = JSON.parse(readFileSync(join(folder, 'manifest.json'), 'utf8'))
    const results = []
    for (const { file, password } of files) results.push(await sheetsOf(join(folder, file), password))
    process.stdout.write(JSON.stringify(results))
}

function fixedRandom() {
    let position = 0
    return length => {
        const bytes = Buffer.alloc(length)
        for (let index = 0; index < length; index++, position++) bytes[index] = (position * 131 + 17) & 255
        return bytes
    }
}

function gradient(length) {
    const data = Buffer.alloc(length)
    for (let index = 0; index < length; index++) data[index] = (index * 31 + (index >> 8)) & 255
    return data
}

async function sealedCases() {
    const crypto = require('crypto')
    const realRandom = crypto.randomBytes
    const { EncryptingSink } = inside('encrypted-sink.js')
    const { BufferSink } = inside('byte-sink.js')
    const sizes = [1, 15, 16, 17, 4079, 4080, 4081, 4087, 4088, 4089, 4095, 4096, 4097, 8192, 65535, 65536, 65537, 200000,
        13835 * 512 - 16, 13836 * 512 - 16, 30300 * 512 - 16]
    const passwords = ['k', 'Zq9 unique \u00e4 \u20ac \ud83d\udd11 password', 'x'.repeat(255)]
    const cases = []
    for (let number = 0; number < sizes.length; number++) {
        const size = sizes[number]
        const password = passwords[number % passwords.length]
        crypto.randomBytes = fixedRandom()
        const output = new BufferSink()
        const sink = new EncryptingSink(() => output, password, undefined)
        sink.write(gradient(size))
        await sink.close()
        crypto.randomBytes = realRandom
        const file = output.toBuffer()
        cases.push({ size, password, length: file.length, sha256: createHash('sha256').update(file).digest('hex') })
    }
    return cases
}

async function writeNpmFiles() {
    const password = 'npm p\u00e4ss \u20ac \ud83d\udd11'
    const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
    const writers = {
        'npm-small.xlsx': async writer => {
            await writer.writeRows([{ cells: [{ value: 'Name' }, { value: 'Salary' }] }, { cells: [{ value: 'Ann' }, { value: 5000 }] }])
        },
        'npm-sheets.xlsx': async writer => {
            await writer.writeRows([{ cells: [{ value: 'Selamat pagi' }, { value: '\u65e5\u672c\u8a9e' }, { value: '\u05e9\u05dc\u05d5\u05dd \ud83d\ude00' }] }])
            await writer.addSheet('Second')
            for (let row = 0; row < 3000; row++) await writer.writeRows([{ cells: [{ value: row }, { value: `row ${row * 2654435761 % 1000003}` }] }])
            await writer.addImage(png, { cell: 'D2' })
        }
    }
    const files = []
    for (const [file, write] of Object.entries(writers)) {
        const writer = npm.createXlsxWriter(join(root, file), { password })
        await write(writer)
        await writer.end()
        files.push({ file, password, sheets: await sheetsOf(join(root, file), password) })
    }
    return files
}

if (process.argv[2] === 'open') {
    await openFiles(process.argv[3])
} else {
    mkdirSync(root, { recursive: true })
    writeFileSync(join(root, 'sealed.json'), JSON.stringify(await sealedCases()) + '\n')
    writeFileSync(join(root, 'npm.json'), JSON.stringify(await writeNpmFiles()) + '\n')
}
