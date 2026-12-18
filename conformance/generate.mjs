import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { unzipSync } from 'fflate'
import { Readable } from 'node:stream'
import { FormulaValue, convertToBuffer, createXlsxWriter, image, link } from '@faber-eng/xlsx-tools'
import { buildFixtures } from './image-fixtures.mjs'
import { imageCases } from './image-cases.mjs'
import { chartCases } from './chart-cases.mjs'
import { widthCases } from './width-cases.mjs'
import { htmlCases } from './html-cases.mjs'

const root = join(dirname(fileURLToPath(import.meta.url)), '..', 'testdata', 'conformance')
const fixtureRoot = join(root, '_fixtures')
const resultRoot = join(root, '_results')
const baseCases = JSON.parse(readFileSync(join(root, 'cases.json'), 'utf8'))
const extraCases = imageCases()
const chartExtra = chartCases()
const widthExtra = widthCases()
const htmlExtra = htmlCases()
const cases = [...baseCases, ...extraCases, ...chartExtra, ...widthExtra, ...htmlExtra]
const fixtures = buildFixtures()

rmSync(fixtureRoot, { recursive: true, force: true })
rmSync(resultRoot, { recursive: true, force: true })
mkdirSync(fixtureRoot, { recursive: true })
mkdirSync(resultRoot, { recursive: true })
for (const [name, bytes] of Object.entries(fixtures)) writeFileSync(join(fixtureRoot, name), bytes)
writeFileSync(join(root, 'image-cases.json'), JSON.stringify(extraCases, null, 1) + '\n')
writeFileSync(join(root, 'chart-cases.json'), JSON.stringify(chartExtra, null, 1) + '\n')
writeFileSync(join(root, 'width-cases.json'), JSON.stringify(widthExtra, null, 1) + '\n')
writeFileSync(join(root, 'html-cases.json'), JSON.stringify(htmlExtra, null, 1) + '\n')

function fixturePath(name) {
    return join(fixtureRoot, name)
}

function dataUri(name, type = 'image/png') {
    return `data:${type};base64,${fixtures[name].toString('base64')}`
}

function imageSource(spec) {
    const bytes = fixtures[spec.fixture] ?? Buffer.alloc(0)
    switch (spec.via) {
        case 'file': return fixturePath(spec.fixture)
        case 'dataUri': return dataUri(spec.fixture)
        case 'reader': return Readable.from([bytes.subarray(0, 10), bytes.subarray(10)])
        default: return bytes
    }
}

function toImage(spec) {
    return { source: imageSource(spec), width: spec.width, height: spec.height, alt: spec.alt }
}

function expandHtml(html) {
    return html.replace(/\{\{(uri|path):([^}|]+)(?:\|([^}]+))?\}\}/g, (match, kind, name, type) => {
        if (kind === 'uri') return dataUri(name, type)
        return fixturePath(name).replace(/\\/g, '/')
    })
}

function resolverFrom(map) {
    if (map === undefined) return undefined
    return src => {
        const entry = map[src]
        if (entry === undefined || entry === null) return undefined
        if (entry.throw !== undefined) throw new Error(entry.throw)
        if (entry.uriOf !== undefined) return dataUri(entry.uriOf)
        if (entry.file !== undefined) return fixturePath(entry.file)
        return fixtures[entry.fixture]
    }
}

function toOptions(options = {}) {
    const result = { ...options }
    if (options.resolveImage !== undefined) result.resolveImage = resolverFrom(options.resolveImage)
    if (options.columnWidthsFill !== undefined) {
        const { times, value, last } = options.columnWidthsFill
        const widths = new Array(times).fill(value)
        widths[times - 1] = last
        result.columnWidths = widths
        delete result.columnWidthsFill
    }
    return result
}

function toChart(spec) {
    const result = { ...spec }
    delete result.categoriesKey
    if (spec.categoriesKey !== undefined) result.categories = { key: spec.categoriesKey }
    result.series = spec.series.map(item => {
        const { key, ...rest } = item
        return key === undefined ? rest : { ...rest, values: { key } }
    })
    return result
}

function toValue(value) {
    if (value !== null && typeof value === 'object' && 'date' in value) return new Date(value.date)
    if (value !== null && typeof value === 'object' && '$formula' in value) return new FormulaValue(value.$formula, toValue(value.result ?? null), value.array)
    return value
}

function toCell(cell) {
    const value = 'repeat' in cell ? cell.repeat.repeat(cell.times) : toValue(cell.value)
    const result = { value, type: cell.type, colspan: cell.colspan, rowspan: cell.rowspan, style: cell.style }
    if (cell.underline !== undefined) result.style = { ...cell.style, underline: cell.underline }
    if (cell.formula !== undefined) result.formula = cell.formula
    if (cell.link !== undefined) result.link = cell.link
    if (cell.list !== undefined) result.list = cell.list
    if (cell.listFormula !== undefined) result.listFormula = cell.listFormula
    if (cell.listLastRow !== undefined) result.listLastRow = cell.listLastRow
    if (cell.image !== undefined) result.image = toImage(cell.image)
    return result
}

function toObjectValue(value) {
    if (value !== null && typeof value === 'object' && !Array.isArray(value)) {
        if ('$formula' in value) return toValue(value)
        if ('$link' in value) return link(value.$link, toValue(value.text))
        if ('$image' in value) {
            const spec = value.$image
            return image(imageSource(spec), { width: spec.width, height: spec.height, alt: spec.alt })
        }
        if (Object.keys(value).length === 1 && 'date' in value) return new Date(value.date)
    }
    return value
}

function toObjects(objects) {
    const result = []
    for (const object of objects) {
        const converted = {}
        for (const key of Object.keys(object)) converted[key] = toObjectValue(object[key])
        result.push(converted)
    }
    return result
}

function toRows(rows) {
    const result = []
    for (const row of rows) {
        const cells = []
        for (let pad = 0; pad < (row.padding ?? 0); pad++) cells.push({ value: null })
        for (const cell of row.cells) cells.push(toCell(cell))
        result.push({ cells, header: row.header })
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

function toHtml(step) {
    if (step.htmlRepeat === undefined) return step.html === undefined ? undefined : expandHtml(step.html)
    const { before, repeat, times, after } = step.htmlRepeat
    return before + repeat.repeat(times) + after
}

async function runStep(writer, step) {
    if (step.call === 'header') return writer.writeHeader(toHtml(step) ?? toRows(step.rows))
    if (step.call === 'chunk') return writer.writeChunk(toHtml(step))
    if (step.call === 'objects') return writer.writeObjects(toObjects(step.objects), step.objectColumns)
    if (step.call === 'rows') return writer.writeRows(toRows(step.rows))
    if (step.call === 'addImage') {
        return writer.addImage(imageSource(step), { cell: step.cell, width: step.width, height: step.height, offsetX: step.offsetX, offsetY: step.offsetY, alt: step.alt })
    }
    if (step.call === 'addChart') return writer.addChart(toChart(step.chart))
    if (step.call === 'addSheet') return writer.addSheet(step.name, {
        position: step.position,
        state: step.state,
        expectedRows: step.expectedRows,
        columnWidths: step.columnWidths,
        columns: step.columns,
        freezeRows: step.freezeRows,
        autoFilter: step.autoFilter,
        maxRowHeight: step.maxRowHeight,
        autoWidth: step.autoWidth,
        maxColumnWidth: step.maxColumnWidth,
    })
    throw new Error(`Unknown step: ${step.call}`)
}

async function runCase(testCase) {
    const options = toOptions(testCase.options)
    const steps = testCase.steps
    if (steps.length === 1 && steps[0].call === 'convert') {
        return convertToBuffer(steps[0].html, options)
    }
    const output = collector()
    const writer = createXlsxWriter(output.stream, options)
    for (const step of steps) await runStep(writer, step)
    const result = await writer.end()
    await new Promise(resolve => output.stream.end(resolve))
    if (result.images !== undefined) {
        writeFileSync(join(resultRoot, `${testCase.name}.json`), JSON.stringify({ images: result.images, skippedImages: result.skippedImages }) + '\n')
    }
    return output.bytes()
}

function writeParts(directory, bytes) {
    const parts = unzipSync(new Uint8Array(bytes))
    for (const [path, content] of Object.entries(parts)) {
        const target = join(directory, path)
        mkdirSync(dirname(target), { recursive: true })
        writeFileSync(target, content)
    }
}

for (const testCase of cases) {
    const directory = join(root, testCase.name)
    rmSync(directory, { recursive: true, force: true })
    mkdirSync(directory, { recursive: true })
    try {
        writeParts(directory, await runCase(testCase))
    } catch (error) {
        const name = error?.cause?.name ?? error?.name
        if (testCase.error === 'ChartError') {
            const real = error?.cause ?? error
            if (real.name !== 'ChartError' || real.code !== testCase.code) throw new Error(`${testCase.name}: expected ChartError ${testCase.code}, got ${real.name} ${real.code}: ${real.message}`)
        }
        if (testCase.checkMessage) writeFileSync(join(directory, 'message.txt'), (error?.cause ?? error).message)
        writeFileSync(join(directory, 'error.txt'), `${name}\n`)
    }
    console.log(testCase.name)
}
