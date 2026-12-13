import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { unzipSync } from 'fflate'
import { convertToBuffer, createXlsxWriter, formula, link } from '@faber-eng/xlsx-tools'

const root = join(dirname(fileURLToPath(import.meta.url)), '..', 'testdata', 'conformance')
const cases = JSON.parse(readFileSync(join(root, 'cases.json'), 'utf8'))

function toValue(value) {
    if (value !== null && typeof value === 'object' && 'date' in value) return new Date(value.date)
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
    return result
}

function toObjectValue(value) {
    if (value !== null && typeof value === 'object' && !Array.isArray(value)) {
        if ('$formula' in value) return formula(value.$formula, toValue(value.result))
        if ('$link' in value) return link(value.$link, toValue(value.text))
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
    if (step.htmlRepeat === undefined) return step.html
    const { before, repeat, times, after } = step.htmlRepeat
    return before + repeat.repeat(times) + after
}

async function runStep(writer, step) {
    if (step.call === 'header') return writer.writeHeader(toHtml(step) ?? toRows(step.rows))
    if (step.call === 'chunk') return writer.writeChunk(toHtml(step))
    if (step.call === 'objects') return writer.writeObjects(toObjects(step.objects), step.objectColumns)
    if (step.call === 'rows') return writer.writeRows(toRows(step.rows))
    if (step.call === 'addSheet') return writer.addSheet(step.name, {
        position: step.position,
        expectedRows: step.expectedRows,
        columnWidths: step.columnWidths,
        columns: step.columns,
        freezeRows: step.freezeRows,
        autoFilter: step.autoFilter,
        maxRowHeight: step.maxRowHeight,
    })
    throw new Error(`Unknown step: ${step.call}`)
}

async function runCase(testCase) {
    const options = testCase.options ?? {}
    const steps = testCase.steps
    if (steps.length === 1 && steps[0].call === 'convert') {
        return convertToBuffer(steps[0].html, options)
    }
    const output = collector()
    const writer = createXlsxWriter(output.stream, options)
    for (const step of steps) await runStep(writer, step)
    await writer.end()
    await new Promise(resolve => output.stream.end(resolve))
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
        writeFileSync(join(directory, 'error.txt'), `${name}\n`)
    }
    console.log(testCase.name)
}
