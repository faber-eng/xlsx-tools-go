import { createHash } from 'node:crypto'
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { commentCases } from './comments-cases.mjs'

if (!process.env.XLSX_TOOLS_PACKAGE) throw new Error('Set XLSX_TOOLS_PACKAGE to dist/index.js of an npm checkout that has comments.')

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..', 'testdata', 'comments')
const packagePath = process.env.XLSX_TOOLS_PACKAGE
const require = createRequire(packagePath)
const npm = require(packagePath)
const { unzipSync } = require('fflate')

const WANTED = /^(\[Content_Types\]\.xml|xl\/comments\d+\.xml|xl\/drawings\/vmlDrawing\d+\.vml|xl\/worksheets\/(sheet\d+\.xml|_rels\/sheet\d+\.xml\.rels))$/
const LARGEST_STORED_PART = 6000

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
    if (value === null || typeof value !== 'object') return value
    if (value.rich !== undefined) return npm.richText(value.rich)
    if (value.date !== undefined) return new Date(value.date)
    if (value.formula !== undefined) return npm.formula(value.formula, value.result)
    return npm.link(value.link, value.text)
}

function note(spec) {
    const { rich, text, ...settings } = spec
    return { ...settings, text: rich === undefined ? text : npm.richText(rich) }
}

function cell(spec) {
    const { value, note: given, image, ...rest } = spec
    const revived = revive(value)
    const result = { ...rest, value: given === undefined ? revived : npm.comment(revived, note(given)) }
    if (given === undefined && value !== null && typeof value === 'object' && value.link !== undefined) {
        result.value = value.text ?? null
        result.link = value.link
    }
    if (image !== undefined) result.image = { source: Buffer.from(image.base64, 'base64'), width: image.width, height: image.height }
    return result
}

function row(spec) {
    const { cells, repeat, pad, ...rest } = spec
    const padding = new Array(pad ?? 0).fill({ value: null })
    return { ...rest, cells: [...padding, ...cells.map(cell)] }
}

function expand(list) {
    const result = []
    for (const spec of list) {
        const built = row(spec)
        for (let index = 0; index < (spec.repeat ?? 1); index++) result.push(built)
    }
    return result
}

async function runStep(writer, step) {
    if (step.call === 'header') return writer.writeHeader(step.html ?? expand(step.rows))
    if (step.call === 'chunk') return writer.writeChunk(step.html)
    if (step.call === 'rows') return writer.writeRows(expand(step.rows))
    if (step.call === 'sheet') return writer.addSheet(step.name)
    if (step.call === 'chart') return writer.addChart({ type: 'column', series: [{ values: step.values }], cell: step.cell })
    if (step.call === 'objects') {
        const objects = step.objects.map(object => {
            const result = {}
            for (const [key, spec] of Object.entries(object)) result[key] = npm.comment(revive(spec.value), note(spec.note))
            return result
        })
        return writer.writeObjects(objects, step.objectColumns)
    }
    throw new Error(`Unknown step: ${step.call}`)
}

async function runCase(testCase) {
    const output = collector()
    const writer = npm.createXlsxWriter(output.stream, { ...testCase.options, dateTimeZone: 'utc' })
    for (const step of testCase.steps) await runStep(writer, step)
    await writer.end()
    await new Promise(resolve => output.stream.end(resolve))
    return output.bytes()
}

function save(path, content) {
    mkdirSync(dirname(path), { recursive: true })
    writeFileSync(path, content)
}

rmSync(root, { recursive: true, force: true })

const cases = commentCases()
for (const testCase of cases) {
    const parts = unzipSync(new Uint8Array(await runCase(testCase)))
    const hashes = []
    for (const [path, content] of Object.entries(parts).sort()) {
        if (!WANTED.test(path)) continue
        if (content.length <= LARGEST_STORED_PART) save(join(root, testCase.name, path), content)
        else hashes.push(`${createHash('sha256').update(content).digest('hex')} ${path}\n`)
    }
    if (hashes.length > 0) save(join(root, testCase.name, 'hashes.txt'), hashes.join(''))
}
save(join(root, 'cases.json'), JSON.stringify(cases) + '\n')
console.log(`${cases.length} cases`)
