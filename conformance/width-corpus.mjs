import { readFileSync, writeFileSync } from 'node:fs'
import { stripTypeScriptTypes } from 'node:module'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const npmSource = join(here, '..', '..', 'xlsx-tools', 'src')
const output = join(here, '..', 'testdata', 'conformance', 'width-corpus.json')

function loadWidthModule() {
    const wide = readFileSync(join(npmSource, 'east-asian-width.ts'), 'utf8')
    const rules = readFileSync(join(npmSource, 'column-width.ts'), 'utf8')
    const stripped = stripTypeScriptTypes(rules)
        .replace(/^import .*$/gm, '')
        .replace(/export function/g, 'function')
    const wideBody = stripTypeScriptTypes(wide).replace(/export const/g, 'const')
    const source = `${wideBody}\nconst DEFAULT_FONT_SIZE = 11\nconst EXCEL_MAX_NUMBER_FORMAT_LENGTH = 255\n${stripped}\nreturn { displayWidth, formattedNumberLength, cellValueWidth }`
    return new Function(source)()
}

const widths = loadWidthModule()

let seed = 20261217
function next() {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0
    return seed
}

function pick(list) {
    return list[next() % list.length]
}

const TEXT_PIECES = [
    'a', 'Z', '0', ' ', '-', '\n', '\r', '\r\n', '\n\n', '\t', 'é', '́', 'ก', 'ᄀ', 'ᅟ', 'ᅠ', ' ',
    '⌚', '〈', '〉', '☔', '❤️', '　', 'あ', 'ア', '中', '鿿', '가', '힣',
    '豈', '︰', '！', '｠', '｡', 'ﾟ', '￠', '￦', '￨', '�',
    '😀', '🇯🇵', '👨‍👩', '𝐀', '𠀀', '丽', '𰀀', '􏿿',
    '🀄', '🤣', '🯾',
]

function randomText() {
    const length = next() % 14
    let text = ''
    for (let index = 0; index < length; index++) text += pick(TEXT_PIECES)
    return text
}

const FORMAT_PIECES = [
    '0', '0', '0', '#', '?', '.', ',', ',', '%', ';', ';', '"', '"abc"', '"日本"', '"😀"', '\\', '\\0', '_', '_)', '*', '* ',
    '[', ']', '[Red]', '[$EUR]', '[$¥-411]', '[$', '[h]', '[mm]', '[ss]', '[$-409]', '$', '-', '+', '(', ')', ' ', 'E+', 'e-', 'E', 'e',
    'General', 'GENERAL', 'g', '@', 'AM/PM', 'am/pm', 'A/P', 'a/p', 'a', 'A', 'y', 'yy', 'yyyy', 'm', 'mm', 'mmm', 'mmmm', 'mmmmm', 'd', 'dd', 'ddd', 'dddd',
    'h', 'hh', 's', 'ss', 'Y', 'M', 'D', 'H', 'S', '/', ':', 'é', '日', '😀', 'İ', 'K',
]

function randomFormat() {
    const length = next() % 14
    let format = ''
    for (let index = 0; index < length; index++) format += pick(FORMAT_PIECES)
    if (next() % 40 === 0) format = format.repeat(1 + next() % 60)
    return format
}

const SPECIAL_VALUES = [
    0, 1, -1, 0.5, -0.5, 1.5, 2.5, 9.5, 99.5, 0.05, 0.005, 0.25, 0.125, 0.995, 0.9999, 999.9999, 1e21, 1e20, 123456789012345680000, 1e-7, 1e-300, 1e300,
    12345.6789, -12345.6789, 1234567.5, 0.1 + 0.2, 4.35, 1.005, 8.345, 45123.75, 1e15, 1e16, 5e-324, Number.MAX_SAFE_INTEGER, 0.000001, 1000, 999, 0.0005,
]

function randomValue() {
    if (next() % 3 === 0) return pick(SPECIAL_VALUES) * (next() % 2 === 0 ? 1 : -1)
    const kind = next() % 4
    if (kind === 0) return next() % 100000
    if (kind === 1) return (next() % 1000000) / 100
    if (kind === 2) return (next() / 4294967296) * Math.pow(10, (next() % 40) - 15)
    return (next() % 2000) / 8
}

const FONT_SIZES = [undefined, undefined, undefined, 11, 8, 9, 10.5, 12, 14, 16, 20, 24, 36, 72, 1]

const texts = []
for (let index = 0; index < 4000; index++) {
    const text = randomText()
    texts.push([text, widths.displayWidth(text)])
}

const numbers = []
const FIXED_FORMATS = ['General', '0', '0.00', '#,##0', '#,##0.00', '0%', '0.00%', '0.00E+00', '#,##0;-#,##0', '#,##0;(#,##0);"zero"', 'yyyy-mm-dd', 'h:mm AM/PM', '[h]:mm:ss', '0,', '0,,', '@', '"x"0', '[$EUR] 0']
for (const format of FIXED_FORMATS) {
    for (const value of SPECIAL_VALUES) {
        for (const sign of [1, -1]) numbers.push([value * sign, format, 0, widths.formattedNumberLength(value * sign, format)])
    }
}
for (let index = 0; index < 16000; index++) {
    const value = randomValue()
    const format = next() % 10 === 0 ? '' : randomFormat()
    const fontSize = pick(FONT_SIZES)
    numbers.push([value, format, fontSize ?? 0, widths.cellValueWidth(value, format === '' ? undefined : format, fontSize)])
}

const longFormats = []
for (const format of ['[$' + 'x'.repeat(300), '0'.repeat(256), '0'.repeat(255), '"' + '日'.repeat(260) + '"', '😀'.repeat(128), '😀'.repeat(127) + '0']) {
    longFormats.push([12345, format, 0, widths.cellValueWidth(12345, format, undefined)])
}

writeFileSync(output, JSON.stringify({ texts, numbers: [...numbers, ...longFormats] }) + '\n')
console.log(`${texts.length} texts, ${numbers.length + longFormats.length} numbers`)
