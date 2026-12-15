import { writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { crc32 } from 'node:zlib'
import { createRequire } from 'node:module'
import { buildGif, buildJpeg, colorPng } from './image-fixtures.mjs'

const require = createRequire(import.meta.url)
const { ImageHeaderParser, readImageHeader, ImageHeaderError } = require('@faber-eng/xlsx-tools/dist/src/image-header.js')

const output = join(dirname(fileURLToPath(import.meta.url)), '..', 'testdata', 'conformance', 'image-header-corpus.json')

class Prng {
    constructor(state) {
        this.state = state
    }

    next() {
        this.state = (this.state + 0x6d2b79f5) >>> 0
        let t = this.state
        t = Math.imul(t ^ (t >>> 15), t | 1)
        t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296
    }

    below(limit) {
        return limit <= 0 ? 0 : Math.floor(this.next() * limit)
    }
}

function u32(value) {
    return [(value >>> 24) & 0xff, (value >>> 16) & 0xff, (value >>> 8) & 0xff, value & 0xff]
}

function pngHeader(options = {}) {
    const data = Buffer.from([...u32(options.width ?? 3), ...u32(options.height ?? 2), options.depth ?? 8, options.colorType ?? 2, options.compression ?? 0, options.filter ?? 0, options.interlace ?? 0])
    const length = options.ihdrLength ?? data.length
    const body = Buffer.concat([Buffer.from('IHDR', 'latin1'), data])
    const chunk = Buffer.concat([Buffer.from(u32(length)), body, Buffer.from(u32(crc32(body)))])
    if (options.corruptCrc) chunk[chunk.length - 1] ^= 0xff
    return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk])
}

function jpegSegment(marker, payload) {
    return [0xff, marker, (payload.length + 2) >> 8, (payload.length + 2) & 0xff, ...payload]
}

function jpegFrame(marker, width, height, components = 3, precision = 8) {
    const payload = [precision, height >> 8, height & 0xff, width >> 8, width & 0xff, components]
    for (let component = 0; component < components; component++) payload.push(component + 1, 0x11, 0)
    return jpegSegment(marker, payload)
}

function verdictOf(bytes) {
    try {
        const info = readImageHeader(Uint8Array.from(bytes))
        return `${info.type}:${info.width}x${info.height}`
    } catch (error) {
        if (!(error instanceof ImageHeaderError)) throw error
        return `${error.code}:${error.message}`
    }
}

function chunkedVerdict(bytes, random) {
    try {
        const parser = new ImageHeaderParser()
        let offset = 0
        while (offset < bytes.length) {
            const size = random.below(4) === 0 ? 1 : 1 + random.below(40)
            parser.push(Uint8Array.from(bytes.subarray(offset, offset + size)))
            offset += size
        }
        const info = parser.finish()
        return `${info.type}:${info.width}x${info.height}`
    } catch (error) {
        if (!(error instanceof ImageHeaderError)) throw error
        return `${error.code}:${error.message}`
    }
}

const SOI = [0xff, 0xd8]
const inputs = []
const push = bytes => inputs.push(Buffer.from(bytes))

push(pngHeader({ width: 65535, height: 1 }))
for (let colorType = 0; colorType < 8; colorType++) {
    for (const depth of [0, 1, 2, 3, 4, 8, 12, 16, 32]) push(pngHeader({ colorType, depth }))
}
for (const interlace of [0, 1, 2, 255]) push(pngHeader({ interlace }))
push(pngHeader({ compression: 1 }))
push(pngHeader({ filter: 1 }))
push(pngHeader({ corruptCrc: true }))
for (const ihdrLength of [0, 12, 14, 13]) push(pngHeader({ ihdrLength }))
for (const width of [0, 1, 65535, 65536, 0x80000000]) {
    push(pngHeader({ width }))
    push(pngHeader({ height: width }))
}
const wrongChunk = Buffer.from(pngHeader())
wrongChunk[12] = 0x58
push(wrongChunk)
for (const length of [0, 1, 5, 8, 11, 12, 15, 16, 19, 20, 24, 25, 26, 27, 28, 29, 30, 32, 33, 34]) push(pngHeader().subarray(0, length))
for (const marker of [0xc0, 0xc1, 0xc2, 0xc3, 0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xcb, 0xcc, 0xcd, 0xce, 0xcf]) push([...SOI, ...jpegFrame(marker, 4, 4)])
push([...SOI, ...jpegSegment(0xc4, [0, 1, 2]), ...jpegSegment(0xcc, [1, 2]), ...jpegSegment(0xc8, []), ...jpegFrame(0xc0, 9, 8)])
push([...SOI, 0xff, 0xff, 0xff, ...jpegSegment(0xe1, new Array(1000).fill(0xff)), 0xff, 0xff, ...jpegSegment(0xed, []), ...jpegFrame(0xc0, 12, 34, 1)])
for (const tail of [[0xff, 0x00], [0xff, 0xd0], [0xff, 0xd7], [0xff, 0x01], [0xff, 0xd8], [0xff, 0xd9], [0x12], [0xff, 0xe0, 0x00, 0x01], [0xff, 0xe0, 0x00, 0x00], [0xff, 0xe0, 0x00, 0x02], jpegSegment(0xda, [1, 2, 3])]) push([...SOI, ...tail])
const fullJpeg = [...SOI, ...jpegSegment(0xe0, [1, 2, 3, 4]), ...jpegFrame(0xc0, 5, 6)]
for (let length = 0; length <= fullJpeg.length; length++) push(fullJpeg.slice(0, length))
for (const components of [0, 1, 2, 3, 4, 5]) push([...SOI, ...jpegFrame(0xc0, 2, 2, components)])
const mismatch = [...SOI, ...jpegFrame(0xc0, 2, 2, 3)]
mismatch[5] = 18
push(mismatch)
for (const precision of [0, 1, 7, 8, 9, 12, 16]) push([...SOI, ...jpegFrame(0xc0, 2, 2, 3, precision)])
push([...SOI, ...jpegFrame(0xc0, 0, 2)])
push([...SOI, ...jpegFrame(0xc0, 2, 0)])
push(buildGif(300, 258, '87a'))
push(buildGif(1, 1))
push(buildGif(0, 5))
push(buildGif(5, 0))
push(buildGif(5, 5).subarray(0, 9))
push(Buffer.from('GIF88a....'))
const riff = tag => [...Buffer.from('RIFF'), 1, 2, 3, 4, ...Buffer.from(tag)]
push(riff('WEBP'))
push(riff('WAVE'))
push(riff('WEB'))
push([...Buffer.from('BM'), 0, 0])
push([0x49, 0x49, 0x2a, 0x00, 8])
push([0x4d, 0x4d, 0x00, 0x2a, 8])
push(Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"/>'))
push(Buffer.from('<?xml version="1.0"?><svg/>'))
push(Buffer.from('<html>'))
push([])
push([0x00, 0x01, 0x02])
for (const bytes of [[0x89, 0x50], [0xff], [0x47, 0x49], [0x49, 0x49], [0x3c], [0x3c, 0x73], [0x3c, 0x3f, 0x78], [0x52, 0x49, 0x46, 0x46, 1, 2, 3]]) push(bytes)

const seeds = [colorPng(5, 4, 1), colorPng(300, 200, 2), buildJpeg(640, 480), buildJpeg(8, 8, 0xc2), buildGif(10, 20), buildGif(3, 3, '87a')]
const SPECIAL = [0x00, 0x01, 0x02, 0xff, 0xfe, 0x80, 0x7f, 0xc0, 0xc2, 0xc3, 0xda, 0xd9, 0xd8, 0x0d, 0x0a]

function mutate(seed, random) {
    let bytes = Uint8Array.from(seed)
    const edits = 1 + random.below(4)
    for (let edit = 0; edit < edits; edit++) {
        const kind = random.below(6)
        const position = random.below(bytes.length)
        if (kind === 0) bytes[position] ^= 1 << random.below(8)
        else if (kind === 1) bytes[position] = SPECIAL[random.below(SPECIAL.length)]
        else if (kind === 2) bytes[position] = random.below(256)
        else if (kind === 3) bytes = bytes.subarray(0, position)
        else if (kind === 4) {
            const insert = Uint8Array.from({ length: 1 + random.below(8) }, () => random.below(256))
            const next = new Uint8Array(bytes.length + insert.length)
            next.set(bytes.subarray(0, position))
            next.set(insert, position)
            next.set(bytes.subarray(position), position + insert.length)
            bytes = next
        } else {
            const next = new Uint8Array(bytes.length - 1)
            next.set(bytes.subarray(0, position))
            next.set(bytes.subarray(position + 1), position)
            bytes = next
        }
        if (bytes.length === 0) return bytes
    }
    return bytes
}

const random = new Prng(0x1ace)
const MUTANTS = 6000
for (let iteration = 0; iteration < MUTANTS; iteration++) push(mutate(seeds[iteration % seeds.length], random))

const splitRandom = new Prng(0x5157)
const corpus = []
const counts = {}
for (const bytes of inputs) {
    const verdict = verdictOf(bytes)
    const chunked = chunkedVerdict(bytes, splitRandom)
    if (chunked !== verdict) throw new Error(`The npm parser gives different verdicts for ${bytes.toString('hex')}`)
    corpus.push({ hex: bytes.toString('hex'), verdict })
    const key = verdict.split(':')[0]
    counts[key] = (counts[key] ?? 0) + 1
}
writeFileSync(output, JSON.stringify(corpus) + '\n')
console.log(`image header corpus: ${corpus.length} inputs`, counts)
