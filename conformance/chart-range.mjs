import { writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { unzipSync, strFromU8 } from 'fflate'
import { createXlsxWriter } from '@faber-eng/xlsx-tools'

const out = join(dirname(fileURLToPath(import.meta.url)), '..', 'testdata', 'conformance', 'chart-range-corpus.json')
const columns = [{ key: 'a', header: 'A' }, { key: 'b', header: 'B' }]
const rows = []
for (let index = 0; index < 12; index++) rows.push({ a: `x${index}`, b: index })

const tokens = ['', '$', 'A', 'B', 'Z', 'AA', 'XFD', 'XFE', 'ZZZ', 'AAAA', 'a', '0', '1', '2', '13', '1048576', '1048577', '99999999', '12345678', ':', ' ', '!', "'", '\n', 'é', 'Ｂ', '١']
const hand = ['B', '$B', 'B2', 'B2:B13', '$B$2:$B$13', 'D9:D2', 'B3:E3', 'C4', 'Sheet1!B2', "'Sheet1'!B2", 'B2:', ':B2', 'B 2', 'B2:B3:B4', '$B$', '1', ' B', 'B\n',
    '=SUM(B2)', 'B2,B3', 'A99999999', 'B1:C', 'A1:B2', 'XFD1048576', 'XFD1048576:XFD1', 'A1:A1048576', 'B'.repeat(40), 'B'.repeat(41), 'A1:A' + '1'.repeat(30), '\u{1F600}'.repeat(21), 'B\u{1F600}']
const letters = ['A', 'B', 'Z', 'AA', 'XFD', 'XFE']
const numbers = ['0', '1', '2', '13', '1048576', '1048577']

const inputs = new Set(hand)
const cells = []
for (const letter of letters) {
    for (const number of numbers) cells.push(letter + number, '$' + letter + '$' + number, '$' + letter + number)
}
for (const first of cells) {
    inputs.add(first)
    for (const second of cells) inputs.add(first + ':' + second)
}
for (const first of tokens) {
    inputs.add(first)
    for (const second of tokens) {
        inputs.add(first + second)
        for (const third of tokens) inputs.add(first + second + third)
    }
}

async function verdict(input) {
    const chunks = []
    const sink = new Writable({ write(chunk, encoding, done) { chunks.push(chunk); done() } })
    const writer = createXlsxWriter(sink)
    await writer.writeObjects(rows, columns)
    try {
        await writer.addChart({ type: 'column', cell: 'F2', series: [{ values: input }] })
    } catch (error) {
        const real = error?.cause ?? error
        return `${real.code}:${real.message}`
    }
    await writer.end()
    await new Promise(resolve => sink.end(resolve))
    const chart = strFromU8(unzipSync(new Uint8Array(Buffer.concat(chunks)))['xl/charts/chart1.xml'])
    return 'ok:' + /<c:val><c:numRef><c:f>(.*?)<\/c:f>/.exec(chart)[1]
}

const corpus = []
for (const input of inputs) corpus.push([input, await verdict(input)])
writeFileSync(out, JSON.stringify(corpus) + '\n')
console.log(`chart-range-corpus: ${corpus.length} inputs`)
