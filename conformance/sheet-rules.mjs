import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { rulesCases, badCases } from './sheet-rules-cases.mjs'

if (!process.env.XLSX_TOOLS_PACKAGE) throw new Error('Set XLSX_TOOLS_PACKAGE to dist/index.js of an npm checkout that has protection and conditional formats.')

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'sheet-rules')
const packagePath = process.env.XLSX_TOOLS_PACKAGE
const require = createRequire(packagePath)
const npm = require(packagePath)
const { unzipSync } = require('fflate')
const { PROTECTION_RANDOM } = require(join(dirname(packagePath), 'src', 'sheet-protection.js'))

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')

function fixedSalts() {
    let position = 0
    PROTECTION_RANDOM.salt = () => {
        const bytes = Buffer.alloc(16)
        for (let index = 0; index < bytes.length; index++, position++) bytes[index] = (position * 131 + 17) & 255
        return bytes
    }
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

function revive(value) {
    if (typeof value === 'string') return value.replace(/@ones:(\d+)/, (_, count) => '1'.repeat(Number(count)))
    if (Array.isArray(value)) return value.map(revive)
    if (value === null || typeof value !== 'object') return value
    if (typeof value.date === 'string' && Object.keys(value).length === 1) return new Date(value.date)
    const result = {}
    for (const key of Object.keys(value)) result[key] = revive(value[key])
    return result
}

async function runStep(writer, step) {
    const { call, ...rest } = step
    if (call === 'header') return writer.writeHeader(rest.html ?? rest.rows)
    if (call === 'chunk') return writer.writeChunk(rest.html)
    if (call === 'rows') return writer.writeRows(rest.rows)
    if (call === 'objects') return writer.writeObjects(rest.objects, rest.objectColumns)
    if (call === 'addImage') return writer.addImage(PNG, { cell: rest.cell })
    if (call === 'addSheet') {
        const { name, ...layout } = rest
        return writer.addSheet(name, layout)
    }
    throw new Error(`Unknown step: ${call}`)
}

async function runCase(testCase) {
    const output = collector()
    const options = revive(testCase.options ?? {})
    const first = testCase.steps[0]
    if (first?.call === 'csv') await npm.csvToXlsx(Buffer.from(first.input), output.stream, options)
    else if (first?.call === 'json') await npm.jsonToXlsx(Buffer.from(first.input), output.stream, options)
    else if (first?.call === 'xls') await npm.xlsToXlsx(Buffer.from(first.input), output.stream, options)
    else {
        const writer = npm.createXlsxWriter(output.stream, options)
        for (const step of revive(testCase.steps)) await runStep(writer, step)
        await writer.end()
    }
    await new Promise(resolve => output.stream.end(resolve))
    return output.bytes()
}

for (const testCase of rulesCases()) {
    if (JSON.stringify(testCase).includes('"date":') && testCase.options?.dateTimeZone !== 'utc') {
        throw new Error(`The case ${testCase.name} has a date, so it needs dateTimeZone: 'utc'.`)
    }
}

rmSync(root, { recursive: true, force: true })
mkdirSync(root, { recursive: true })

for (const testCase of rulesCases()) {
    fixedSalts()
    const parts = unzipSync(new Uint8Array(await runCase(testCase)))
    for (const [path, content] of Object.entries(parts)) {
        const target = join(root, testCase.name, path)
        mkdirSync(dirname(target), { recursive: true })
        writeFileSync(target, content)
    }
}
writeFileSync(join(root, 'cases.json'), JSON.stringify(rulesCases()) + '\n')

const errors = []
for (const bad of badCases()) {
    let message
    try {
        const writer = npm.createXlsxWriter(collector().stream, revive(bad.options))
        await writer.abort()
    } catch (error) {
        message = error.message
    }
    if (message === undefined) throw new Error(`No error: ${JSON.stringify(bad.options).slice(0, 200)}`)
    errors.push({ options: bad.options, message })
}
writeFileSync(join(root, 'errors.json'), JSON.stringify(errors) + '\n')
console.log(`${rulesCases().length} cases, ${errors.length} errors`)
