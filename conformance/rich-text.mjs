import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { richTextCases, templateSources } from './rich-text-cases.mjs'

if (!process.env.XLSX_TOOLS_PACKAGE) throw new Error('Set XLSX_TOOLS_PACKAGE to dist/index.js of an npm checkout that has rich text.')

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'rich-text')
const packagePath = process.env.XLSX_TOOLS_PACKAGE
const require = createRequire(packagePath)
const npm = require(packagePath)
const { unzipSync, zipSync, strToU8 } = require('fflate')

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
    if (Array.isArray(value)) return value.map(revive)
    if (value === null || typeof value !== 'object') return value
    if (Array.isArray(value.rich)) return npm.richText(value.rich)
    const result = {}
    for (const key of Object.keys(value)) result[key] = revive(value[key])
    return result
}

async function runStep(writer, step) {
    const { call, ...rest } = step
    if (call === 'header') return writer.writeHeader(rest.html ?? revive(rest.rows))
    if (call === 'chunk') return writer.writeChunk(rest.html)
    if (call === 'rows') return writer.writeRows(revive(rest.rows))
    if (call === 'objects') return writer.writeObjects(revive(rest.objects), rest.objectColumns)
    throw new Error(`Unknown step: ${call}`)
}

async function runCase(testCase, sources) {
    const output = collector()
    let writer
    let template
    if (testCase.template) {
        template = await npm.openTemplate(sources.get(testCase.template))
        writer = template.createWriter(output.stream, testCase.options)
    } else {
        writer = npm.createXlsxWriter(output.stream, testCase.options)
    }
    for (const step of testCase.steps) await runStep(writer, step)
    await writer.end()
    await template?.close()
    await new Promise(resolve => output.stream.end(resolve))
    return output.bytes()
}

function save(path, content) {
    mkdirSync(dirname(path), { recursive: true })
    writeFileSync(path, content)
}

rmSync(root, { recursive: true, force: true })

const sources = new Map()
for (const [name, parts] of Object.entries(templateSources())) {
    const files = {}
    for (const [path, text] of Object.entries(parts)) files[path] = [strToU8(text), { mtime: new Date(2026, 0, 1) }]
    const bytes = Buffer.from(zipSync(files))
    sources.set(name, bytes)
    save(join(root, 'templates', `${name}.xlsx`), bytes)
}

const cases = richTextCases()
for (const testCase of cases) {
    const parts = unzipSync(new Uint8Array(await runCase(testCase, sources)))
    for (const [path, content] of Object.entries(parts)) save(join(root, testCase.name, path), content)
}
save(join(root, 'cases.json'), JSON.stringify(cases) + '\n')
console.log(`${cases.length} cases`)
