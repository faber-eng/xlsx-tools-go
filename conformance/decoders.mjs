import { createHash } from 'node:crypto'
import { createRequire } from 'node:module'
import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'

const here = dirname(fileURLToPath(import.meta.url))
const require = createRequire(import.meta.url)
const packageRoot = dirname(require.resolve('@faber-eng/xlsx-tools-decoders/package.json'))
const { createLegacyDecoder, Utf8Sink } = require(join(packageRoot, 'dist', 'src', 'legacy-decoders.js'))
const { TEXT_ENCODING_LABELS, TEXT_ENCODING_NAMES, labelEncoding } = require(join(packageRoot, 'dist', 'src', 'text-encoding.js'))

const outputFolder = join(here, '..', 'testdata', 'conformance', 'decoders')
mkdirSync(outputFolder, { recursive: true })

const MULTI_BYTE = ['shift_jis', 'euc-jp', 'gb18030', 'big5', 'euc-kr']
const SINGLE_BYTE = TEXT_ENCODING_NAMES.filter(name => !name.startsWith('utf-') && !MULTI_BYTE.includes(name) && name !== 'gbk')

function seeded(seed) {
    let state = seed >>> 0
    return () => {
        state = (state + 0x6d2b79f5) >>> 0
        let t = state
        t = Math.imul(t ^ (t >>> 15), t | 1)
        t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296
    }
}

function decodeSplit(encoding, bytes, cuts) {
    const decoder = createLegacyDecoder(encoding)
    const out = new Utf8Sink(16)
    let start = 0
    for (const cut of cuts) {
        decoder.decode(bytes.subarray(start, cut), out)
        start = cut
    }
    decoder.decode(bytes.subarray(start), out)
    decoder.finish(out)
    return Buffer.from(out.bytes.buffer, out.bytes.byteOffset, out.length)
}

function hashInputs(encoding, inputs) {
    const hash = createHash('sha256')
    const separator = Buffer.from([0xff])
    let count = 0
    for (const input of inputs) {
        hash.update(decodeSplit(encoding, Uint8Array.from(input), []))
        hash.update(separator)
        count++
    }
    return { count, sha256: hash.digest('hex') }
}

function* exhaustiveInputs(encoding) {
    for (let first = 0; first < 256; first++) yield [first]
    for (let first = 0x80; first < 256; first++) for (let second = 0; second < 256; second++) yield [first, second]
    if (encoding === 'euc-jp') {
        for (let second = 0xa0; second < 256; second++) for (let third = 0xa0; third < 256; third++) yield [0x8f, second, third]
    }
    if (encoding === 'gb18030') {
        for (let first = 0x81; first <= 0xfe; first++) {
            for (let second = 0x30; second <= 0x39; second++) {
                for (let third = 0x81; third <= 0xfe; third++) for (let fourth = 0x30; fourth <= 0x39; fourth++) yield [first, second, third, fourth]
            }
        }
        const leads = [0x81, 0x82, 0x84, 0x8f, 0x90, 0xe3, 0xfe]
        for (const first of leads) {
            for (let second = 0x30; second < 0x3a; second++) {
                for (let third = 0x80; third < 256; third++) for (let fourth = 0x2f; fourth < 0x3b; fourth++) yield [first, second, third, fourth]
            }
        }
        for (let first = 0x81; first <= 0xfe; first += 7) {
            for (let second = 0x30; second <= 0x39; second++) {
                for (let third = 0x30; third <= 0x39; third++) for (let fourth = 0; fourth < 256; fourth += 3) yield [first, second, third, fourth]
            }
        }
    }
}

const POOLS = {
    'shift_jis': { leads: [[0x81, 0x9f], [0xe0, 0xfc]], trails: [[0x40, 0x7e], [0x80, 0xfc]], singles: [[0xa1, 0xdf]], special: [0x80, 0xa0, 0xfd, 0xff] },
    'euc-jp': { leads: [[0xa1, 0xfe], [0x8e, 0x8e], [0x8f, 0x8f]], trails: [[0xa1, 0xfe]], singles: [[0xa1, 0xdf]], special: [0x80, 0x8d, 0x8e, 0x8f, 0xff] },
    'gb18030': { leads: [[0x81, 0xfe]], trails: [[0x40, 0x7e], [0x80, 0xfe], [0x30, 0x39]], singles: [[0x80, 0x80]], special: [0x80, 0xff] },
    'big5': { leads: [[0x81, 0xfe]], trails: [[0x40, 0x7e], [0xa1, 0xfe]], singles: [], special: [0x80, 0xff] },
    'euc-kr': { leads: [[0x81, 0xfe]], trails: [[0x41, 0xfe]], singles: [], special: [0x80, 0xff] }
}

function pick(next, ranges) {
    const range = ranges[Math.floor(next() * ranges.length)]
    return range[0] + Math.floor(next() * (range[1] - range[0] + 1))
}

function randomInput(encoding, next, length) {
    const pool = POOLS[encoding]
    const bytes = []
    while (bytes.length < length) {
        const roll = next()
        if (roll < 0.25) bytes.push(Math.floor(next() * 0x80))
        else if (roll < 0.7) {
            bytes.push(pick(next, pool.leads))
            if (encoding === 'gb18030' && next() < 0.4) {
                bytes.push(0x30 + Math.floor(next() * 10), pick(next, [[0x81, 0xfe]]), 0x30 + Math.floor(next() * 10))
            } else {
                bytes.push(pick(next, pool.trails))
            }
        } else if (roll < 0.8 && pool.singles.length > 0) bytes.push(pick(next, pool.singles))
        else if (roll < 0.9) bytes.push(pool.special[Math.floor(next() * pool.special.length)])
        else bytes.push(Math.floor(next() * 256))
    }
    return Uint8Array.from(bytes.slice(0, length))
}

function randomCuts(next, length) {
    const roll = next()
    if (roll < 0.2 || length < 2) return []
    if (roll < 0.35 && length <= 64) {
        const cuts = []
        for (let at = 1; at < length; at++) cuts.push(at)
        return cuts
    }
    const count = roll < 0.7 ? 1 : 2 + Math.floor(next() * 4)
    const cuts = new Set()
    for (let index = 0; index < count; index++) cuts.add(1 + Math.floor(next() * (length - 1)))
    return [...cuts].sort((a, b) => a - b)
}

function makeCases(encoding, seed) {
    const next = seeded(seed)
    const cases = []
    const lengths = []
    for (let index = 0; index < 500; index++) lengths.push(1 + Math.floor(next() * next() * 48))
    for (let index = 0; index < 8; index++) lengths.push(1500 + Math.floor(next() * 600))
    for (const length of lengths) {
        const input = randomInput(encoding, next, length)
        const cuts = randomCuts(next, input.length)
        cases.push({ input: Buffer.from(input).toString('hex'), cuts, output: decodeSplit(encoding, input, cuts).toString('hex') })
    }
    return cases
}

const multiByte = {}
let seed = 1
for (const encoding of MULTI_BYTE) {
    multiByte[encoding] = { exhaustive: hashInputs(encoding, exhaustiveInputs(encoding)), cases: makeCases(encoding, seed++ * 7919) }
    console.log(encoding, multiByte[encoding].exhaustive.count, 'exhaustive inputs')
}
writeFileSync(join(outputFolder, 'multi-byte.json.gz'), gzipSync(JSON.stringify(multiByte), { level: 9 }))

const singleByte = {}
for (const name of SINGLE_BYTE) {
    const high = []
    for (let byte = 0x80; byte < 256; byte++) high.push(decodeSplit(name, Uint8Array.of(byte), []).toString('utf8').codePointAt(0))
    singleByte[name] = high
}
writeFileSync(join(outputFolder, 'single-byte.json'), JSON.stringify(singleByte) + '\n')

const labelProbes = new Set(['', ' ', 'utf-32', 'utf-32le', 'replacement', 'iso-2022-jp', 'x-user-defined', 'hz-gb-2312', 'gb 2312', 'latin-1', 'utf-8 ', 'KOI8-R', 'İso-8859-1', 'Windows-1252 ', ' gbk', 'a'.repeat(1000)])
for (const label of TEXT_ENCODING_LABELS.keys()) {
    labelProbes.add(label)
    labelProbes.add(label.toUpperCase())
    labelProbes.add(`\t ${label}\n`)
    labelProbes.add(label + 'x')
}
const probes = []
for (const label of labelProbes) probes.push([label, labelEncoding(label) ?? null])
const labels = { names: TEXT_ENCODING_NAMES, labels: Object.fromEntries(TEXT_ENCODING_LABELS), probes }
writeFileSync(join(outputFolder, 'labels.json'), JSON.stringify(labels) + '\n')
console.log(SINGLE_BYTE.length, 'single-byte encodings,', TEXT_ENCODING_LABELS.size, 'labels,', probes.length, 'probes')
