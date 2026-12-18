import { gzipSync } from 'node:zlib'
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { openWorkbook } from '@faber-eng/xlsx-tools'
import { SAMPLES } from './encoded-samples.mjs'
import { zoneDateTexts } from './zone-dates.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const npmText = join(here, '..', '..', 'xlsx-tools', 'test', 'fixtures', 'read', 'text')
const textRoot = join(here, '..', 'testdata', 'read', 'text')
const filesRoot = join(textRoot, 'files')
const expectedRoot = join(textRoot, 'expected')

const entries = new Map()

function add(name, bytes, options) {
    if (entries.has(name)) throw new Error(`Duplicate file ${name}`)
    entries.set(name, { bytes: typeof bytes === 'string' ? Buffer.from(bytes, 'utf8') : bytes, options })
}

function addFixture(name, relative) {
    if (entries.has(name)) throw new Error(`Duplicate file ${name}`)
    entries.set(name, { bytes: readFileSync(join(npmText, relative)) })
}

for (const name of [
    'bank-statement-1252.xls', 'erp-excel-html.xls', 'excel-2003-1904.xml', 'excel-tab.txt', 'excel-unicode.txt', 'hidden-tables.xls',
    'nested-layout.xls', 'sap-export.xls', 'sections.xls', 'spans.xls', 'spreadsheetml-hand.xml', 'utf16be-bom.xls', 'utf16le-bom.xls',
    'utf16le-no-bom.xls', 'utf8-bom.xls', 'utf8-no-meta.xls'
]) addFixture(`fx-${name}`, name)
addFixture('fx-excel-web.htm', 'excel-web/excel-web.htm')
for (const name of ['filelist.xml', 'sheet001.htm', 'stylesheet.css', 'tabstrip.htm']) addFixture(`fx-excel-web-files-${name}`, `excel-web/excel-web_files/${name}`)

const xmlHead = '<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet" xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet">'
const workbookTag = xmlHead.substring(xmlHead.indexOf('<Workbook'))
const table = rows => `<html><body><table>${rows}</table></body></html>`
const sml = (sheets, head = '') => `${xmlHead}${head}${sheets}</Workbook>`
const worksheet = (rows, name = 'Sheet1') => `<Worksheet ss:Name="${name}"><Table>${rows}</Table></Worksheet>`
const data = (type, text) => `<Cell><Data ss:Type="${type}">${text}</Data></Cell>`
const smlOne = (type, text) => sml(worksheet(`<Row>${data(type, text)}</Row>`))
const utf16le = text => Buffer.concat([Buffer.from([0xff, 0xfe]), Buffer.from(text, 'utf16le')])
const utf16be = text => {
    const body = Buffer.from(text, 'utf16le')
    body.swap16()
    return Buffer.concat([Buffer.from([0xfe, 0xff]), body])
}
const bytesOf = (...parts) => Buffer.concat(parts.map(part => (Buffer.isBuffer(part) ? part : typeof part === 'string' ? Buffer.from(part, 'latin1') : Buffer.from([part]))))
const attributes = count => Array.from({ length: count }, (_, index) => ` a${index}=1`).join('')

add('ok-html-simple', table('<tr><td>a</td><td>12</td><td>2021-03-15</td><td>TRUE</td></tr><tr><td>007</td><td>1,234.56</td><td>1.234,56</td><td>12%</td></tr>'))
add('ok-html-unclosed-cells', '<table><tr><td>a<td>b<tr><td>c<td>d')
add('ok-html-entities', table('<tr><td>&amp;lt; &lt; &#65; &#x42; &nbsp;x&euro; &unknown; &#128; &#0; &#xD800; &#x110000; &amp</td></tr>'))
add('ok-html-entity-declarations-stay-literal', '<!DOCTYPE lolz [<!ENTITY lol9 "lol lol lol"><!ENTITY lol8 "&lol9;&lol9;">]><table><tr><td>&lol9; &lol8;</td></tr></table>')
add('ok-html-external-references-never-fetched', '<!DOCTYPE html SYSTEM "http://127.0.0.1:9/dtd"><html><head><link rel=stylesheet href="http://127.0.0.1:9/s.css"><link rel=stylesheet href="file:///etc/passwd"><script src="http://127.0.0.1:9/a.js"></script></head><body><iframe src="file:///etc/passwd"></iframe><img src="http://127.0.0.1:9/i.png"><table background="http://127.0.0.1:9/b.png"><tr><td class="x"><img src="file:///etc/passwd">cell</td></tr></table></body></html>')
add('ok-html-br-and-blocks', table('<tr><td>a<br>b<br/>c<p>d<div>e</div><li>f</td><td>  x   y  </td><td>&nbsp;</td></tr>'))
add('ok-html-spans', table('<tr><td colspan=2>a</td><td rowspan=2>b</td></tr><tr><td>c</td><td>d</td></tr><tr><td colspan=100000>e</td><td>f</td></tr><tr><td rowspan=1000000000>g</td></tr><tr><td>h</td></tr>'))
add('ok-html-nested-table-is-own-sheet', '<table><tr><td>before<table><tr><td>inner</td></tr></table>after</td><td>x</td></tr></table>')
add('ok-html-table-in-table-is-sibling', '<table><tr><td>a</td></tr><table><tr><td>b</td></tr></table></table>')
add('ok-html-sections-order', '<table><caption>cap</caption><tfoot><tr><td>foot</td></tr></tfoot><thead><tr><th>head</th></tr></thead><tbody><tr><td>body</td></tr></tbody></table>')
add('ok-html-implied-row', '<table><td>a</td><td>b</td><tr><td>c</td></table>')
add('ok-html-script-style-comment-skipped', '<table><tr><td>a<script>var s="<table><tr><td>no</td></tr></table>"</script><style>td{x:y}</style><!-- <td>no</td> -->b<textarea><td>no</td></textarea></td></tr></table>')
add('ok-html-types', table('<tr><td>TRUE</td><td>FALSE</td><td>true</td><td>2021-03-15</td><td>2021-03-15 10:30:15.123</td><td>15/03/2021</td><td>0012345678901234</td><td>123456789012</td><td>12345678901</td><td>-1.5e3</td><td>(1,234.56)</td><td> 42 </td></tr>'))
add('ok-html-excel-hints', '<html xmlns:x="urn:schemas-microsoft-com:office:excel"><style><!-- .num{mso-number-format:"\\#\\,\\#\\#0\\.00";} .text{mso-number-format:"\\@";} .date{mso-number-format:"dd\\/mm\\/yyyy";} td.gen{mso-number-format:General} --></style><table><tr><td class=text>00123</td><td x:num="44270" class=date>15/03/2021</td><td x:num>1,234</td><td x:str="abc">z</td><td x:bool>TRUE</td><td x:bool="0">x</td><td x:err="#DIV/0!">#DIV/0!</td><td style="mso-number-format:\'\\@\'">0042</td><td style="vnd.ms-excel.numberformat:@">0043</td><td x:num="bad">q</td><td class="num date">7</td></tr></table></html>')
add('ok-html-excel-spacer-row', '<table><tr><td>a</td></tr><![if supportMisalignedColumns]><tr height=0 style="display:none"><td></td><td></td></tr><![endif]></table>')
add('ok-html-spacer-row-with-data-stays', '<table><tr><td>a</td></tr><tr height=0 style="display:none"><td>keep</td></tr></table>')
add('ok-html-nul-becomes-replacement', Buffer.from('<table><tr><td>a\u0000b</td></tr></table>'))
add('ok-html-doctype-skipped-to-first-gt', '<!DOCTYPE x [<!ENTITY a "b">]><table><tr><td>c</td></tr></table>')
add('ok-html-text-before-html-tag', 'Report title\n<html><table><tr><td>a</td></tr></table></html>')
add('ok-html-17-tables-sequential', '<table><tr><td>1</td></tr></table>'.repeat(17))
add('ok-html-16-nested-tables', '<table><tr><td>'.repeat(16) + 'x' + '</td></tr></table>'.repeat(16))
add('ok-html-256-attributes', `<table><tr><td${attributes(256)}>a</td></tr></table>`)
add('ok-html-4096-tables', '<table><tr><td>1</td></tr></table>'.repeat(4096))
add('ok-html-classes-past-limit', `<style>${Array.from({ length: 4200 }, (_, index) => `.c${index}{mso-number-format:"\\@"}`).join('')}</style><table><tr><td class=c0>12</td><td class=c4199>34</td></tr></table>`)
add('ok-html-ampersands-linear', table(`<tr><td>${'&a'.repeat(20000)}</td><td title="${'&'.repeat(20000)}">${'&#'.repeat(5000)}</td></tr>`))
add('ok-html-style-attribute-declarations', table(`<tr><td style="${';'.repeat(50000)}">a</td><td style="${'a:b;'.repeat(10000)}">b</td></tr>`))
add('ok-html-spaces-in-cell', table(`<tr><td>${'a '.repeat(20000)}</td></tr>`))
add('ok-html-br-lines-in-cell', table(`<tr><td>${'a<br>'.repeat(5000)}</td></tr>`))
add('ok-html-divs-nested', table(`<tr><td>${'<div>'.repeat(5000)}x</td></tr>`))
add('ok-html-data-uri-skipped', table(`<tr><td>a<img src="data:image/png;base64,${'A'.repeat(200000)}">b</td></tr>`))
add('ok-html-title-textarea-raw', '<title><table><tr><td>no</td></tr></table></title><table><tr><td>yes</td></tr></table>')
add('ok-html-case-insensitive-tags', '<TABLE><TR><TD>A</TD><TH>B</TH></TR></TABLE>')
add('ok-html-less-than-text', table('<tr><td>1 < 2 and a<b</td></tr>'))
add('ok-html-meta-charset-1252', bytesOf('<meta charset=windows-1252><table><tr><td>caf', 0xe9, ' ', 0x80, ' ', 0x81, '</td></tr></table>'))
add('ok-html-meta-http-equiv-latin1', bytesOf('<meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1"><table><tr><td>', 0xe9, 0x93, '</td></tr></table>'))
add('ok-html-undeclared-valid-utf8', bytesOf('<table><tr><td>', 0xc3, 0xa9, 0xe2, 0x82, 0xac, '</td></tr></table>'))
add('ok-html-undeclared-invalid-utf8-is-1252', bytesOf('<table><tr><td>', 0xe9, 0x80, '</td></tr></table>'))
add('ok-html-meta-utf16-without-bom-reads-utf8', '<meta charset=utf-16><table><tr><td>a</td></tr></table>')
add('ok-html-bom-wins-over-meta', bytesOf(0xef, 0xbb, 0xbf, '<meta charset=windows-1252><table><tr><td>', 0xc3, 0xa9, '</td></tr></table>'))
add('ok-html-utf8-bom', bytesOf(0xef, 0xbb, 0xbf, '<table><tr><td>caf', 0xc3, 0xa9, '</td></tr></table>'))
add('ok-html-utf16le-bom', utf16le('<table><tr><td>a\u00e9\u{1f600}</td><td>2</td></tr></table>'))
add('ok-html-utf16be-bom', utf16be('<table><tr><td>a\u00e9\u{1f600}</td><td>2</td></tr></table>'))
add('ok-html-utf16le-nul-pattern', Buffer.from('<table><tr><td>a</td></tr></table>', 'utf16le'))
add('ok-html-utf16le-odd-length', Buffer.concat([utf16le('<table><tr><td>a</td></tr></table>'), Buffer.from([0x41])]))
for (const [label, sequence] of [['c0-80', [0xc0, 0x80]], ['e2-82-41', [0xe2, 0x82, 0x41]], ['ed-a0-80', [0xed, 0xa0, 0x80]], ['f4-90-80-80', [0xf4, 0x90, 0x80, 0x80]], ['lone-80', [0x80]], ['f0-9f-98', [0xf0, 0x9f, 0x98]]]) {
    add(`ok-html-invalid-utf8-${label}`, Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('<table><tr><td>a'), Buffer.from(sequence), Buffer.from('b</td></tr></table>')]))
}
add('ok-html-invalid-utf8-at-end-of-file', Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('<table><tr><td>a'), Buffer.from([0xf0, 0x9f, 0x98])]))
add('ok-html-utf8-split-at-block-boundary', Buffer.concat([Buffer.from(`<meta charset=utf-8><table><tr><td>${'a'.repeat(65536 - 40)}`), Buffer.from('\u{1f600}'.repeat(10)), Buffer.from('</td></tr></table>')]))
add('ok-html-block-boundary-reference', `<table><tr><td>${'a'.repeat(65536 - 34 - 3)}&amp;&lt;&#x1F600;&euro;</td></tr></table>`)
add('ok-html-whatwg-entities', table('<tr><td>&ge; &le; &ne; &infin; &alpha; &check; &rArr; &hearts;</td><td>&NotNestedGreaterGreater; &NotEqualTilde; &ThickSpace; &fjlig;</td><td>&Aacute; &AMP; &LT; &COPY; &REG; &Amp; &ALPHA; &gE;</td></tr>'))
add('ok-html-legacy-entities-without-semicolon', table('<tr><td>&notit; &amp &copy2 &copy &AMP &COPY &lt &gt &quot</td><td>&Aacute &frac12x &eacute! &nbsp&nbsp &para= &notin; &notin</td><td>&notanentity &noti; &not &nots &ampere &ltx</td></tr>'))
add('ok-html-numeric-references-without-semicolon', table('<tr><td>&#169 &#x41 &#X41; &#65;&#66 &#169x &#x41g &#xAbc &#x1F600 &#128512</td><td>&#128 &#159 &#150 &#129 &#141 &#160 &#127</td><td>&#0 &#x0; &#xD800 &#xDFFF; &#55357 &#x110000 &#1114112; &#4294967296 &#x10FFFF</td></tr>'))
add('ok-html-numeric-reference-digit-cap', table(`<tr><td>&#${'0'.repeat(29)}65;</td><td>&#${'0'.repeat(30)}65;</td><td>&#${'0'.repeat(31)}65;</td><td>&#x${'0'.repeat(29)}41;</td><td>&#x${'0'.repeat(30)}41;</td><td>&#${'9'.repeat(31)} &#${'9'.repeat(32)}</td></tr>`))
add('ok-html-bad-references-stay-text', table('<tr><td>&#; &#x; &# &#x &#xg &#a &#-1; &#+1; & &&amp; &#&#65; &</td><td>&name &n; &n&amp; a&b c&d; &#65 ;</td><td>&unknown; &Lt; &1; &a;</td></tr>'))
add('ok-html-entity-attribute-rule', table('<tr><td x:str="&notit; &amp=1 &copy1 &copy; &amp &amp. &amp; &AMP= &lt2 &lt-">a</td><td x:str="&notin &notin; &not= &not &not! &para &para2">b</td><td x:str="x&copy=y">c</td><td x:str="x&copy y">d</td></tr>'))
add('ok-html-entities-not-decoded-in-raw-text', table('<tr><td>a<script>&ge;</script>b<style>&ge;</style>c<!-- &ge; -->d<textarea>&ge;</textarea>e&ge;</td></tr>'))
add('ok-html-lone-less-than-at-end-of-cell', '<table><tr><td>a<')
add('ok-html-lone-less-than-after-table', '<table><tr><td>a</td></tr></table><')
add('ok-html-less-than-before-non-letter-at-end', '<table><tr><td>1 < 2 <3 <')
add('ok-html-reference-at-end-of-input', '<table><tr><td>a &amp')
add('ok-html-numeric-reference-at-end-of-input', '<table><tr><td>a &#x41')
add('ok-html-legacy-reference-at-end-of-input', '<table><tr><td>a &notit')
add('ok-html-ampersand-at-end-of-input', '<table><tr><td>a &')
add('ok-html-unclosed-tag-at-end-is-dropped', '<table><tr><td>a</td></tr></table><td')
add('bad-html-unclosed-textarea', '<table><tr><td>a<textarea>x</td></tr></table>')
add('bad-html-unclosed-title', '<title>x<table><tr><td>a</td></tr></table>')
add('bad-html-unclosed-xmp-iframe', '<table><tr><td>a</td></tr></table><xmp>x')
add('bad-html-unclosed-noscript', '<table><tr><td>a</td></tr></table><noscript>x')
add('bad-html-unclosed-question-mark', '<table><tr><td>a</td></tr></table><?php x')
add('bad-html-unclosed-comment-in-cell', '<table><tr><td>a<!-- x</td></tr></table>')
{
    const SIZE = 65536
    const references = [
        ['&NotNestedGreaterGreater;', 1], ['&NotNestedGreaterGreater;', 13], ['&notit;', 3], ['&amp', 2], ['&#x41', 3], ['&#169', 1], ['&copy2', 4],
        [`&${'a'.repeat(40)};`, 20], [`&#${'0'.repeat(30)}65;`, 15], ['&notin;', 6], ['&ge;', 2], ['&#x1F600', 5]
    ]
    let text = '<table>'
    for (const [reference, before] of references) {
        const rowStart = '<tr><td>x'
        const overhead = '<!---->'.length + rowStart.length
        const boundary = Math.ceil((text.length + overhead + before + 1) / SIZE) * SIZE
        const pad = boundary - before - text.length - overhead
        text += `<!--${'p'.repeat(pad)}-->${rowStart}${reference}</td></tr>`
    }
    add('ok-html-block-boundary-references', text + '</table>')
}

add('bad-html-frames-main-page', '<html><head><meta name="Excel Workbook Frameset"></head><frameset><frame src="a.htm"></frameset></html>')
add('bad-html-no-table', '<html><body><p>nothing</p></body></html>')
add('bad-html-nested-17', '<table><tr><td>'.repeat(17) + 'x' + '</td></tr></table>'.repeat(17))
add('bad-html-tag-2mib', table(`<tr><td title="${'x'.repeat(2 * 1048576)}">a</td></tr>`))
add('bad-html-257-attributes', `<table><tr><td${attributes(257)}>a</td></tr></table>`)
add('bad-html-cell-text-2mib', table(`<tr><td>${'a'.repeat(2 * 1048576)}</td></tr>`))
add('bad-html-cells-past-16384', `<table><tr>${'<td>1</td>'.repeat(16385)}</tr></table>`)
add('bad-html-cell-after-wide-rowspan', `<table><tr>${'<td colspan=1000 rowspan=3>a</td>'.repeat(16)}<td colspan=384 rowspan=3>b</td></tr><tr><td>x</td></tr></table>`)
add('bad-html-4097-tables', '<table><tr><td>1</td></tr></table>'.repeat(4097))
add('bad-html-unclosed-comment', '<table><tr><td>a</td></tr></table><!-- never closed')
add('bad-html-unclosed-script', '<table><tr><td>a</td></tr></table><script>var x = 1')
add('bad-html-unclosed-style', '<table><tr><td>a</td></tr></table><style>td{}')
add('bad-html-unclosed-plaintext', '<table><tr><td>a</td></tr></table><plaintext>rest')
add('bad-html-unclosed-declaration', '<table><tr><td>a</td></tr></table><!DOCTYPE x')
add('bad-html-unclosed-attribute-quote', '<table><tr><td title="never closed>a</td></tr></table>')
add('bad-html-max-text-chars', table('<tr><td>abcdef</td><td>ghijkl</td></tr>'), { maxTextChars: 8 })
add('bad-html-max-cells', '<table><tr><td>a<td>b<td>c<tr><td>d</table>', { maxCells: 3 })
add('lim-html-max-cells-exact', '<table><tr><td>a<td>b<td>c<tr><td>d</table>', { maxCells: 4 })
add('bad-html-max-cells-rowspan-amplification', `<table><tr>${'<td rowspan=65534 colspan=1000>a'.repeat(16)}<td rowspan=65534 colspan=383>a${'<tr><td>1'.repeat(40)}</table>`, { maxCells: 100000 })
add('bad-html-max-uncompressed-bytes', table('<tr><td>a</td></tr>'.repeat(100)), { maxUncompressedBytes: 1000 })
add('ok-html-max-uncompressed-bytes-twice-size', table('<tr><td>a</td></tr>'.repeat(100)), { maxUncompressedBytes: 100000 })
add('bad-html-max-source-bytes', table('<tr><td>a</td></tr>'.repeat(100)), { maxSourceBytes: 100 })
add('bad-html-nested-bytes-budget', '<table><tr><td>'.repeat(16) + 'x'.repeat(5000) + '</td></tr></table>'.repeat(16), { maxUncompressedBytes: 30000 })
add('bad-html-utf16-budget', utf16le('<table><tr><td>a</td></tr></table>'), { maxUncompressedBytes: 40 })

add('ok-sml-simple', sml(worksheet(`<Row>${data('String', 'a')}${data('Number', '1.5')}${data('Boolean', '1')}${data('Error', '#DIV/0!')}</Row><Row ss:Index="4">${data('DateTime', '2021-03-15T10:30:00.000')}</Row>`)))
add('ok-sml-datetime-and-date-styles', sml(worksheet('<Row><Cell ss:StyleID="d"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="c"><Data ss:Type="Number">44271</Data></Cell><Cell><Data ss:Type="DateTime">1899-12-31T12:00:00.000</Data></Cell><Cell><Data ss:Type="DateTime">1900-02-29T00:00:00.000</Data></Cell><Cell><Data ss:Type="DateTime">bad</Data></Cell><Cell><Data ss:Type="DateTime">2021-02-30T00:00:00</Data></Cell></Row>'), '<Styles><Style ss:ID="d"><NumberFormat ss:Format="Short Date"/></Style><Style ss:ID="c" ss:Parent="d"/></Styles>'))
add('ok-sml-1904', sml(worksheet('<Row><Cell ss:StyleID="d"><Data ss:Type="Number">1000</Data></Cell><Cell><Data ss:Type="DateTime">1904-01-02T00:00:00.000</Data></Cell></Row>'), '<ExcelWorkbook><Date1904/></ExcelWorkbook><Styles><Style ss:ID="d"><NumberFormat ss:Format="yyyy-mm-dd"/></Style></Styles>'))
add('ok-sml-gaps-span-merge', sml(worksheet(`<Row>${data('String', 'a')}</Row><Row ss:Index="4" ss:Span="2">${data('String', 'b')}<Cell ss:MergeAcross="2"><Data ss:Type="String">m</Data></Cell><Cell><Data ss:Type="String">after</Data></Cell><Cell ss:Index="9" ss:MergeDown="3"><Data ss:Type="String">i</Data></Cell></Row><Row>${data('String', 'c')}</Row>`)))
add('ok-sml-hidden-sheets', sml(`<Worksheet ss:Name="a"><Table/></Worksheet><Worksheet ss:Name="b"><Table/><WorksheetOptions><Visible>SheetHidden</Visible></WorksheetOptions></Worksheet><Worksheet ss:Name="c"><Table><Row>${data('String', 'x')}</Row></Table><WorksheetOptions><Visible>SheetVeryHidden</Visible></WorksheetOptions></Worksheet><Worksheet/>`))
add('ok-sml-rich-text-comment-phonetic', sml(worksheet('<Row><Cell><Data ss:Type="String">a<B>b</B><I><U>c</U></I></Data><Comment><Data>no</Data></Comment></Cell><Cell><Data ss:Type="String">x<PhoneticText>ignored</PhoneticText>y</Data></Cell><Cell><Data ss:Type="String"><![CDATA[a < b & c]]></Data></Cell><Cell><Data ss:Type="String"></Data></Cell></Row>')))
add('ok-sml-references', smlOne('String', '&amp;&lt;&gt;&quot;&apos;&#65;&#x42;&#10;&#x10FFFF;&#xD7FF;&#xE000;'))
add('ok-sml-surrogate-pair', smlOne('String', 'a&#xD83D;&#xDE00;b&#55357;&#56832;'))
add('ok-sml-formula-cached', sml(worksheet('<Row><Cell ss:Formula="=1+1"><Data ss:Type="Number">2</Data></Cell><Cell ss:HRef="http://x"><Data ss:Type="String">link</Data></Cell></Row>')))
add('ok-sml-prefixed-no-declaration', '<ss:Workbook xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"><ss:Worksheet ss:Name="p"><ss:Table><ss:Row><ss:Cell><ss:Data ss:Type="Number">1</ss:Data></ss:Cell></ss:Row></ss:Table></ss:Worksheet></ss:Workbook>')
add('ok-sml-nested-depth-254', `${xmlHead}${'<x>'.repeat(254)}${'</x>'.repeat(254)}<Worksheet ss:Name="a"><Table/></Worksheet></Workbook>`)
add('bad-sml-nested-depth-256', `${xmlHead}${'<x>'.repeat(256)}${'</x>'.repeat(256)}<Worksheet ss:Name="a"><Table/></Worksheet></Workbook>`)
add('bad-sml-nested-depth-257', `${xmlHead}${'<x>'.repeat(257)}${'</x>'.repeat(257)}<Worksheet ss:Name="a"><Table/></Worksheet></Workbook>`)
add('ok-sml-table-end-tag-in-attribute', sml(`<Worksheet ss:Name="a"><Table x="</Table>"><Row>${data('String', 'in')}</Row></Table></Worksheet><Worksheet ss:Name="b"><Table><Row>${data('String', 'second')}</Row></Table></Worksheet>`))
add('ok-sml-table-skip-comment-cdata', sml('<Worksheet ss:Name="a"><Table><!-- </Table> --><Row><Cell><Data ss:Type="String"><![CDATA[</Table>]]></Data></Cell></Row></Table></Worksheet>'))
add('ok-sml-4096-worksheets', sml('<Worksheet ss:Name="s"><Table/></Worksheet>'.repeat(4096)))
add('ok-sml-65536-styles', sml(worksheet(`<Row>${data('Number', '1')}</Row>`), `<Styles>${Array.from({ length: 65536 }, (_, index) => `<Style ss:ID="s${index}"/>`).join('')}</Styles>`))
add('ok-sml-style-parent-loop', sml(worksheet('<Row><Cell ss:StyleID="a"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="c"><Data ss:Type="Number">1</Data></Cell></Row>'), '<Styles><Style ss:ID="a" ss:Parent="b"/><Style ss:ID="b" ss:Parent="a"/><Style ss:ID="c" ss:Parent="c"/></Styles>'))
add('ok-sml-style-parent-chain-16', sml(worksheet('<Row><Cell ss:StyleID="s16"><Data ss:Type="Number">44270</Data></Cell><Cell ss:StyleID="s17"><Data ss:Type="Number">44270</Data></Cell></Row>'), `<Styles><Style ss:ID="s0"><NumberFormat ss:Format="Short Date"/></Style>${Array.from({ length: 17 }, (_, index) => `<Style ss:ID="s${index + 1}" ss:Parent="s${index}"/>`).join('')}</Styles>`))
add('ok-sml-cell-index-16384', sml(worksheet('<Row><Cell ss:Index="16384"><Data ss:Type="Number">1</Data></Cell></Row>')), { maxCells: 100000 })
add('ok-sml-windows-1252-declaration', Buffer.concat([Buffer.from(`<?xml version="1.0" encoding="windows-1252"?>${workbookTag}<Worksheet ss:Name="w"><Table><Row><Cell><Data ss:Type="String">caf`), Buffer.from([0xe9, 0x80]), Buffer.from('</Data></Cell></Row></Table></Worksheet></Workbook>')]))
add('ok-sml-utf8-no-declaration-invalid-bytes', Buffer.concat([Buffer.from(`${workbookTag}<Worksheet ss:Name="w"><Table><Row><Cell><Data ss:Type="String">a`), Buffer.from([0xe2, 0x82]), Buffer.from('Z</Data></Cell></Row></Table></Worksheet></Workbook>')]))
add('ok-sml-utf16le-bom', utf16le(sml(worksheet(`<Row>${data('String', 'a\u00e9\u{1f600}')}</Row>`))))
add('ok-sml-utf16be-bom', utf16be(sml(worksheet(`<Row>${data('String', 'a\u00e9\u{1f600}')}</Row>`))))
add('ok-sml-utf8-bom', Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from(sml(worksheet(`<Row>${data('String', 'caf\u00e9')}</Row>`)))]))
add('lim-sml-max-cells-exact', smlOne('String', 'a'), { maxCells: 1 })
add('ok-sml-xml-declaration-utf16-lies', `<?xml version="1.0" encoding="utf-16"?>${workbookTag}<Worksheet ss:Name="a"><Table/></Worksheet></Workbook>`)
add('bad-sml-max-cells', sml(worksheet(`<Row>${data('String', 'a')}${data('String', 'b')}</Row>`)), { maxCells: 1 })
add('bad-sml-max-text-chars', sml(worksheet(`<Row>${data('String', 'abcdef')}${data('String', 'ghijkl')}</Row>`)), { maxTextChars: 8 })
add('bad-sml-doctype-billion-laughs', (() => {
    let doctype = '<!DOCTYPE lolz [<!ENTITY lol "lol">'
    for (let level = 1; level <= 9; level++) {
        const previous = level === 1 ? 'lol' : `&lol${level - 1};`
        doctype += `<!ENTITY lol${level} "${previous.repeat(10)}">`
    }
    return `<?xml version="1.0"?>${doctype + ']>'}${workbookTag}<Worksheet ss:Name="a"><Table><Row><Cell><Data ss:Type="String">&lol9;</Data></Cell></Row></Table></Worksheet></Workbook>`
})())
for (const [label, target] of [['file', 'file:///etc/passwd'], ['http', 'http://127.0.0.1:9/x'], ['path', '/etc/passwd']]) {
    add(`bad-sml-xxe-${label}`, `<?xml version="1.0"?><!DOCTYPE x [<!ENTITY xxe SYSTEM "${target}">]>${workbookTag}<Worksheet ss:Name="a"><Table><Row><Cell><Data ss:Type="String">&xxe;</Data></Cell></Row></Table></Worksheet></Workbook>`)
}
add('bad-sml-entity-without-doctype', smlOne('String', '&xxe;'))
add('bad-sml-unknown-reference', smlOne('String', '&nosuch;'))
for (const [label, reference] of [['zero', '&#0;'], ['hex-zero', '&#x0;'], ['high-surrogate', '&#xD800;'], ['decimal-surrogate', '&#55296;'], ['low-surrogate', '&#xDFFF;'], ['past-max', '&#x110000;'], ['high-without-low', '&#xD83D;x'], ['low-first', '&#xDE00;&#xD83D;'], ['high-then-bad', '&#xD83D;&#0;']]) {
    add(`bad-sml-reference-${label}`, smlOne('String', reference))
}
add('bad-sml-attribute-2mib', sml(`<Worksheet ss:Name="${'x'.repeat(2 * 1048576)}"><Table/></Worksheet>`))
add('bad-sml-sheet-name-2000', sml(`<Worksheet ss:Name="${'x'.repeat(2000)}"><Table/></Worksheet>`))
add('bad-sml-cell-text-2mib', sml(worksheet(`<Row><Cell><Data ss:Type="String">${'a<B>b</B>'.repeat(600000)}</Data></Cell></Row>`)))
add('bad-sml-4097-worksheets', sml('<Worksheet ss:Name="s"><Table/></Worksheet>'.repeat(4097)))
add('bad-sml-65537-styles', sml(worksheet(`<Row>${data('Number', '1')}</Row>`), `<Styles>${Array.from({ length: 65537 }, (_, index) => `<Style ss:ID="s${index}"/>`).join('')}</Styles>`))
add('bad-sml-nul', Buffer.from(`${xmlHead}<Worksheet ss:Name="a"><Table><Row><Cell><Data ss:Type="String">a\u0000b</Data></Cell></Row></Table></Worksheet></Workbook>`))
{
    const full = sml(worksheet(`<Row>${data('String', 'a')}</Row>`))
    for (const cut of [1, 12, 40]) add(`bad-sml-cut-${cut}-from-end`, full.substring(0, full.length - cut))
    add('bad-sml-cut-at-200', full.substring(0, 200))
}
add('bad-sml-unclosed-table', `${xmlHead}<Worksheet ss:Name="a"><Table><Row>`)
add('bad-sml-cell-index-16385', sml(worksheet('<Row><Cell ss:Index="16385"><Data ss:Type="Number">1</Data></Cell></Row>')))
add('bad-sml-row-index-1048577', sml(worksheet(`<Row ss:Index="1048577">${data('Number', '1')}</Row>`)))
add('bad-sml-row-span-past-limit', sml(worksheet(`<Row ss:Index="1048000" ss:Span="2000">${data('Number', '1')}</Row>`)))
add('bad-sml-nan-number', smlOne('Number', 'abc'))
add('bad-sml-empty-number', smlOne('Number', ''))
add('bad-sml-end-tag-without-start', `</a>${sml(worksheet(`<Row>${data('String', 'a')}</Row>`))}`)
add('bad-sml-end-tags-then-deep', `${'</a>'.repeat(300)}${xmlHead}<Worksheet ss:Name="a"><Table/></Worksheet></Workbook>`)
add('bad-sml-root-not-workbook', '<?xml version="1.0"?><Workbook2 xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"/>')
add('bad-sml-budget-two-passes', sml(`<Worksheet ss:Name="s"><Table><Row>${data('String', 'cell')}</Row></Table></Worksheet>`.repeat(50)), { maxUncompressedBytes: 3000 })
add('bad-sml-max-source-bytes', smlOne('String', 'a'), { maxSourceBytes: 50 })
add('ok-sml-encoding-shift-jis-empty', `<?xml version="1.0" encoding="shift_jis"?>${workbookTag}</Workbook>`)

add('ok-tsv-simple', 'a\tb\tc\n1\t2.5\tTRUE\n\n2021-03-15\t007\t"x\ty\nz"\n')
add('ok-tsv-crlf-trailing-empties', 'a\tb\t\t\r\nc\t\t\t\r\n')
add('ok-tsv-last-record-without-newline', 'a\tb\n1\t2')
add('ok-tsv-windows-1252', bytesOf('name\tprice\ncaf', 0xe9, '\t', 0x80, '12\n'))
add('ok-tsv-utf16le-bom', utf16le('a\tb\n1\t\u00e9\u{1f600}\n'))
add('ok-tsv-utf16be-bom', utf16be('a\tb\n1\t\u00e9\u{1f600}\n'))
add('ok-tsv-utf16le-odd-length', Buffer.concat([utf16le('a\tb\n1\t2\n'), Buffer.from([0x41])]))
add('ok-tsv-utf8-bom', bytesOf(0xef, 0xbb, 0xbf, 'a\tb\n', 0xc3, 0xa9, '\t1\n'))
add('bad-detect-tsv-nul-in-head', Buffer.from('a\tb\u0000c\n1\t2\n'))
add('ok-tsv-nul-after-head-becomes-replacement', Buffer.from(`a\tb\n${'x\ty\n'.repeat(20000)}q\u0000r\ts\n`))
for (const [label, sequence] of [['c0-80', [0xc0, 0x80]], ['e2-82-41', [0xe2, 0x82, 0x41]], ['ed-a0-80', [0xed, 0xa0, 0x80]], ['f4-90-80-80', [0xf4, 0x90, 0x80, 0x80]], ['lone-80', [0x80]]]) {
    add(`ok-tsv-invalid-utf8-${label}`, Buffer.concat([Buffer.from('a\tb\n1\t'), Buffer.from(sequence), Buffer.from('z\n')]))
}
add('ok-tsv-invalid-utf8-f0-9f-98-at-end', Buffer.concat([Buffer.from('a\tb\n1\t'), Buffer.from([0xf0, 0x9f, 0x98])]))
add('ok-tsv-types', 'x\ty\n12\t2021-03-15 10:30\n')
add('ok-html-zone-dates', table(zoneDateTexts.map(text => `<tr><td>${text}</td><td>x</td></tr>`).join('')))
add('ok-tsv-zone-dates', 'a\tb\n' + zoneDateTexts.map(text => `${text}\tx`).join('\n') + '\n')
add('lim-tsv-max-cells', 'a\tb\n1\t2\n', { maxCells: 4 })
add('bad-tsv-max-cells', 'a\tb\n1\t2\n', { maxCells: 3 })
add('bad-tsv-quote-not-closed', 'a\tb\n"1\t2\n')
add('bad-tsv-field-too-long', `a\tb\n${'x'.repeat(40000)}\t2\n`)
add('bad-tsv-too-many-fields', `a${'\tb'.repeat(16384)}\n`)
add('bad-tsv-max-uncompressed-bytes', 'a\tb\n'.repeat(1000), { maxUncompressedBytes: 3999 })
add('lim-tsv-max-uncompressed-bytes-exact', 'a\tb\n'.repeat(1000), { maxUncompressedBytes: 4000 })
add('bad-tsv-max-text-chars', 'abcdef\tghijkl\n', { maxTextChars: 8 })
add('bad-tsv-far-right-max-cells', `${'\t'.repeat(16000)}x\n`.repeat(30), { maxCells: 100000 })

add('bad-detect-comma-text', 'a,b,c\n1,2,3\n')
add('bad-detect-semicolon-text', 'a;b;c\n1;2;3\n')
add('bad-detect-plain-words', 'this is plain text with no separator at all')
add('bad-detect-empty', Buffer.alloc(0))
add('bad-detect-binary-noise', Buffer.from([0x01, 0x02, 0x03, 0x00, 0x04, 0xff, 0xfd]))
add('bad-detect-utf32le-bom', Buffer.concat([Buffer.from([0xff, 0xfe, 0, 0]), Buffer.from('<\0\0\0', 'latin1')]))
add('bad-detect-utf32be-bom', Buffer.concat([Buffer.from([0, 0, 0xfe, 0xff]), Buffer.from([0, 0, 0, 0x3c])]))
add('ok-detect-meta-shift-jis-ascii', '<meta charset=shift_jis><table><tr><td>a</td></tr></table>')
add('bad-detect-meta-label-with-control-chars', '<meta charset=ab\u0001cd><table><tr><td>a</td></tr></table>')
add('bad-detect-xml-not-spreadsheetml', '<?xml version="1.0"?><data><item/></data>')
add('bad-detect-csv-with-binary-first-line', Buffer.from([0x61, 0x2c, 0x01, 0x0a, 0x62]))
add('ok-detect-ss-prefixed-workbook', '<ss:Workbook xmlns:ss="urn:schemas-microsoft-com:office:spreadsheet"/>')
add('ok-detect-doctype-html-uppercase', '<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01//EN"><table><tr><td>a</td></tr></table>')
add('bad-detect-old-biff-0009', Buffer.concat([Buffer.from([0x09, 0x00, 6, 0, 0, 0, 0x10, 0, 0, 0]), Buffer.alloc(100)]))
add('bad-detect-pk-only', Buffer.concat([Buffer.from('PK'), Buffer.alloc(100)]))


const ascii = text => Buffer.from(text, 'latin1')
const cellRows = (cell, columns = 2) => {
    const row = parts => bytesOf('<tr>', ...parts, '</tr>')
    return [row([...Array(columns)].flatMap(() => ['<td>', ...cell, '</td>'])), row(['<td>12</td><td>2021-03-15</td>'])]
}
const htmlWithMeta = (label, cell) => bytesOf(`<html><head><meta http-equiv="Content-Type" content="text/html; charset=${label}"></head><body><table>`, ...cellRows(cell), '</table></body></html>')
const htmlCharsetMeta = (label, cell) => bytesOf(`<meta charset="${label}"><table>`, ...cellRows(cell), '</table>')
const htmlPlain = cell => bytesOf('<table>', ...cellRows(cell), '</table>')
const smlBody = cell => bytesOf(workbookTag, '<Worksheet ss:Name="S"><Table><Row><Cell><Data ss:Type="String">', ...cell, '</Data></Cell><Cell><Data ss:Type="Number">5</Data></Cell></Row></Table></Worksheet></Workbook>')
const smlWithDeclaration = (label, cell) => Buffer.concat([ascii(`<?xml version="1.0" encoding="${label}"?>`), smlBody(cell)])
const tsvOf = cell => bytesOf('name\tqty\n', ...cell, '\t12\n', ...cell, '\t2021-03-15\n')

for (const sample of SAMPLES) {
    const { tag, label, alias, bytes } = sample
    add(`ok-html-meta-${tag}`, htmlWithMeta(label, bytes))
    add(`ok-html-meta-alias-${tag}`, htmlCharsetMeta(alias, bytes))
    add(`ok-html-option-${tag}`, htmlPlain(bytes), { encoding: label })
    add(`ok-html-option-alias-${tag}`, htmlPlain(bytes), { encoding: ` ${alias} ` })
    add(`ok-sml-declared-${tag}`, smlWithDeclaration(label, bytes))
    add(`ok-sml-declared-alias-${tag}`, smlWithDeclaration(alias, bytes))
    add(`ok-sml-option-${tag}`, smlBody(bytes), { encoding: label })
    add(`ok-tsv-option-${tag}`, tsvOf(bytes), { encoding: label })
    add(`ok-tsv-option-alias-${tag}`, tsvOf(bytes), { encoding: alias })
}

const wideCell = [0x93, 0xfa, 0x96, 0x7b, 0x8c, 0xea]
const wideRows = count => Buffer.concat(Array.from({ length: count }, () => bytesOf('<tr><td>', ...wideCell, '</td><td>x</td></tr>')))
add('ok-html-shift-jis-large', Buffer.concat([ascii('<meta charset=shift_jis><table>'), wideRows(40000), ascii('</table>')]))
add('ok-html-shift-jis-block-boundaries', Buffer.concat([ascii('<meta charset=shift_jis><table><tr><td>'), Buffer.from(Array.from({ length: 70000 }, (_, index) => [0x93, 0xfa][index % 2])), ascii('</td></tr></table>')]))
add('ok-tsv-gb18030-block-boundaries', Buffer.concat([ascii('a\tb\n'), Buffer.concat(Array.from({ length: 7000 }, () => bytesOf(0x90, 0x30, 0x81, 0x30, 0xd6, 0xd0, 0x81, 0x30, 0x81, 0x30, '\t1\n')))]), { encoding: 'gb18030' })
add('ok-tsv-shift-jis-large', Buffer.concat([ascii('a\tb\n'), Buffer.concat(Array.from({ length: 30000 }, () => bytesOf(...wideCell, '\t7\n')))]), { encoding: 'shift_jis' })
add('ok-tsv-euc-kr-large', Buffer.concat([ascii('a\tb\n'), Buffer.concat(Array.from({ length: 30000 }, () => bytesOf(0xc7, 0xd1, 0xb1, 0xdb, '\t7\n')))]), { encoding: 'euc-kr' })
add('ok-html-invalid-shift-jis-bytes', htmlWithMeta('shift_jis', [0x81, 0x20, 0xff, 0x41, 0x81]))
add('ok-html-invalid-big5-bytes', htmlWithMeta('big5', [0x81, 0x40, 0xa4, 0x20, 0xfe]))
add('ok-tsv-invalid-euc-jp-truncated', Buffer.concat([ascii('a\tb\n1\t'), Buffer.from([0x8f, 0xb0])]), { encoding: 'euc-jp' })
add('ok-tsv-invalid-gb18030-truncated', Buffer.concat([ascii('a\tb\n1\t'), Buffer.from([0x81, 0x30, 0x81])]), { encoding: 'gb18030' })
add('ok-tsv-shift-jis-nul-becomes-replacement', Buffer.concat([ascii('a\tb\n'), ascii('x\ty\n'.repeat(20000)), ascii('1\tx'), Buffer.from([0x00, 0x93, 0xfa]), ascii('\n')]), { encoding: 'shift_jis' })
add('ok-html-sniff-falls-back-to-windows-1252', htmlPlain([0x63, 0x61, 0x66, 0xe9, 0x80]))
add('ok-sml-no-declaration-is-utf8', smlBody([0xc3, 0xa9, 0xe2, 0x82, 0xac]))
add('ok-sml-option-without-declaration-windows-1251', smlBody([0xcf, 0xf0, 0xe8]), { encoding: 'windows-1251' })

add('ok-html-bom-utf8-wins-over-meta', Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), htmlWithMeta('shift_jis', [0xc3, 0xa9, 0xe2, 0x82, 0xac])]))
add('ok-html-bom-utf8-wins-over-option', Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), htmlPlain([0xc3, 0xa9, 0xe2, 0x82, 0xac])]), { encoding: 'shift_jis' })
add('ok-html-bom-utf16le-wins-over-meta', utf16le('<meta charset=windows-1251><table><tr><td>é€</td></tr></table>'))
add('ok-html-bom-utf16le-wins-over-option', utf16le('<table><tr><td>é€</td></tr></table>'), { encoding: 'windows-1251' })
add('ok-html-bom-utf16be-wins-over-option', utf16be('<table><tr><td>é€</td></tr></table>'), { encoding: 'shift_jis' })
add('ok-sml-bom-utf8-wins-over-declaration', Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), smlWithDeclaration('windows-1251', [0xc3, 0xa9])]))
add('ok-sml-bom-utf16le-wins-over-option', utf16le(smlOne('String', 'é€')), { encoding: 'euc-kr' })
add('ok-tsv-bom-utf8-wins-over-option', bytesOf(0xef, 0xbb, 0xbf, 'a\tb\n', 0xc3, 0xa9, '\t1\n'), { encoding: 'shift_jis' })
add('ok-tsv-bom-utf16le-wins-over-option', utf16le('a\tb\n1\té\u{1f600}\n'), { encoding: 'big5' })
add('ok-tsv-bom-utf16be-wins-over-option', utf16be('a\tb\n1\té\u{1f600}\n'), { encoding: 'windows-1251' })

add('ok-html-option-wins-over-meta-windows-1251', htmlWithMeta('windows-1251', [0x93, 0xfa, 0x96, 0x7b]), { encoding: 'shift_jis' })
add('ok-html-option-wins-over-meta-utf8', htmlWithMeta('utf-8', [0x63, 0x61, 0x66, 0xe9]), { encoding: 'windows-1252' })
add('ok-html-option-utf8-wins-over-meta-shift-jis', htmlWithMeta('shift_jis', [0xc3, 0xa9, 0xe2, 0x82, 0xac]), { encoding: 'utf-8' })
add('ok-html-option-wins-over-unsupported-meta', htmlWithMeta('iso-2022-jp', [0x63, 0x61, 0x66, 0xe9]), { encoding: 'windows-1252' })
add('ok-sml-option-wins-over-declaration', smlWithDeclaration('UTF-8', [0x93, 0xfa, 0x96, 0x7b]), { encoding: 'shift_jis' })
add('ok-sml-option-wins-over-unsupported-declaration', smlWithDeclaration('utf-32', [0x93, 0xfa, 0x96, 0x7b]), { encoding: 'shift_jis' })
add('ok-html-option-utf16le-without-bom', Buffer.from('<table><tr><td>é€</td></tr></table>', 'utf16le'), { encoding: 'utf-16le' })
add('ok-html-option-utf16be-without-bom', Buffer.from('<table><tr><td>é€</td></tr></table>', 'utf16le').swap16(), { encoding: 'utf-16be' })
add('ok-tsv-option-utf16le-without-bom', Buffer.from('a\tb\n1\té\u{1f600}\n', 'utf16le'), { encoding: 'UTF-16LE' })
add('ok-tsv-option-utf16be-without-bom', Buffer.from('a\tb\n1\té\u{1f600}\n', 'utf16le').swap16(), { encoding: 'utf-16be' })
add('ok-tsv-option-utf8-on-invalid-bytes', bytesOf('a\tb\n1\t', 0xe9, 0xff, '\n'), { encoding: 'utf8' })
const xlsxFixture = readFileSync(join(here, '..', 'testdata', 'read', 'files', 'sheet-types-shared-strings-part-missing.xlsx'))
add('ok-xlsx-ignores-encoding-option', xlsxFixture, { encoding: 'shift_jis' })
add('bad-option-encoding-on-xlsx', xlsxFixture, { encoding: 'nope' })

for (const [tag, label] of [
    ['utf-32', 'utf-32'], ['utf-32le', 'utf-32le'], ['iso-2022-jp', 'iso-2022-jp'], ['iso-2022-kr', 'iso-2022-kr'],
    ['hz-gb-2312', 'hz-gb-2312'], ['x-user-defined', 'x-user-defined'], ['ucs-4', 'ucs-4'], ['empty', '']
]) {
    if (label !== '') add(`bad-html-meta-unsupported-${tag}`, htmlWithMeta(label, [0x61]))
    add(`bad-sml-declared-unsupported-${tag}`, smlWithDeclaration(label, [0x61]))
}
add('bad-html-meta-unsupported-long-label', htmlWithMeta('x'.repeat(100), [0x61]))
add('bad-html-meta-unsupported-non-ascii-label', htmlCharsetMeta('café', [0x61]))
for (const label of ['utf-32', 'iso-2022-jp', 'x-user-defined', 'replacement', 'hz-gb-2312', 'nope', '', ' ', 'UTF-32LE', 'ascii2']) {
    add(`bad-option-encoding-${label === '' ? 'empty' : label === ' ' ? 'space' : label.replace(/[^a-z0-9-]/gi, '_')}`, htmlPlain([0x61]), { encoding: label })
}
add('bad-option-encoding-on-tsv', bytesOf('a\tb\n1\t2\n'), { encoding: 'iso-2022-jp' })

const modes = [
    { name: 'utc', options: { dateTimeZone: 'utc' } },
    { name: 'notypes', options: { types: false, dateTimeZone: 'utc' } },
    { name: 'serial', options: { dates: false, dateTimeZone: 'utc' } },
    { name: 'blank', options: { blankRows: true, dateTimeZone: 'utc' } },
]

function encodeValue(value) {
    if (value === null) return null
    if (value instanceof Date) return { date: Number.isNaN(value.getTime()) ? null : value.toISOString() }
    if (typeof value === 'number' && !Number.isFinite(value)) return { number: String(value) }
    return value
}

async function collectRows(workbook, sheet, options, shape) {
    const rows = []
    try {
        if (shape === 'rows') {
            for await (const row of workbook.rows(sheet, options)) rows.push({ number: row.number, values: row.values.map(encodeValue) })
        } else {
            for await (const object of workbook.objects(sheet, options)) {
                const pairs = []
                for (const key of Object.keys(object).sort()) pairs.push([key, encodeValue(object[key])])
                rows.push(pairs)
            }
        }
    } catch (error) {
        return { error: error.code ?? error.name }
    }
    return { rows }
}

async function expectedFor(file, options) {
    let workbook
    try {
        workbook = await openWorkbook(file, options)
    } catch (error) {
        return { openError: error.code ?? error.name }
    }
    try {
        const result = { format: workbook.format, sheets: workbook.sheets.map(sheet => ({ name: sheet.name, index: sheet.index, state: sheet.state })), reads: [] }
        for (const sheet of workbook.sheets) {
            for (const mode of modes) {
                const read = await collectRows(workbook, sheet.index, mode.options, 'rows')
                result.reads.push({ sheet: sheet.index, mode: mode.name, ...read })
            }
            const objects = await collectRows(workbook, sheet.index, { dateTimeZone: 'utc' }, 'objects')
            result.reads.push({ sheet: sheet.index, mode: 'objects', ...objects })
        }
        return result
    } finally {
        await workbook.close()
    }
}

const scratchRoot = join(here, 'scratch-text')
rmSync(scratchRoot, { recursive: true, force: true })
mkdirSync(scratchRoot, { recursive: true })
rmSync(filesRoot, { recursive: true, force: true })
rmSync(expectedRoot, { recursive: true, force: true })
mkdirSync(filesRoot, { recursive: true })
mkdirSync(expectedRoot, { recursive: true })

for (const name of [...entries.keys()].sort()) {
    const entry = entries.get(name)
    const target = join(filesRoot, name)
    if (entry.bytes.length > 100000) writeFileSync(`${target}.gz`, gzipSync(entry.bytes, { level: 9, mtime: 0 }))
    else writeFileSync(target, entry.bytes)
    writeFileSync(join(scratchRoot, name), entry.bytes)
    const result = await expectedFor(join(scratchRoot, name), entry.options ?? {})
    const failed = result.openError !== undefined || (result.reads ?? []).some(read => read.error !== undefined)
    if (!failed && name.startsWith('bad-')) throw new Error(`${name} did not fail`)
    if (failed && name.startsWith('ok-')) throw new Error(`${name} failed: ${JSON.stringify(result).slice(0, 300)}`)
    const json = Buffer.from(JSON.stringify(entry.options === undefined ? result : { ...result, options: entry.options }) + '\n')
    if (json.length > 65536) writeFileSync(join(expectedRoot, `${name}.json.gz`), gzipSync(json, { level: 9 }))
    else writeFileSync(join(expectedRoot, `${name}.json`), json)
    console.log(name, result.openError ?? (failed ? 'read error' : 'ok'), `${entry.bytes.length}b`)
}
rmSync(scratchRoot, { recursive: true, force: true })
