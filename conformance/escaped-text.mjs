import { createHash } from 'node:crypto'
import { createRequire } from 'node:module'
import { resolve } from 'node:path'

const source = process.env.XLSX_TOOLS_XML
if (!source) throw new Error('Set XLSX_TOOLS_XML to dist/src/xml.js of an npm checkout of version 0.34.1 or later')
const { escapeExcelText } = createRequire(import.meta.url)(resolve(source))

const pieces = ['_', 'x', 'X', '0041', '_x005F_', '_x0041_', 'f', '&', '<', '\u0001', '\u{1F600}']
let state = 20261225

function next(limit) {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0
    return (state >>> 16) % limit
}

const hash = createHash('sha256')
for (let index = 0; index < 20000; index++) {
    let text = ''
    const count = 1 + next(30)
    for (let piece = 0; piece < count; piece++) text += pieces[next(pieces.length)]
    hash.update(escapeExcelText(text), 'utf8')
    hash.update('\n')
}
console.log(hash.digest('hex'))
