const table = rows => `<table>${rows}</table>`
const cellRow = (...cells) => `<tr>${cells.map(cell => `<td>${cell}</td>`).join('')}</tr>`
const convert = (name, html, extra = {}) => ({ name, ...extra, steps: [{ call: 'convert', html }] })
const chunks = (name, parts, extra = {}) => ({ name, ...extra, steps: parts.map(html => ({ call: 'chunk', html })) })
const failing = (name, html) => convert(name, html, { error: 'Error', checkMessage: true })
const attributes = count => Array.from({ length: count }, (_, index) => ` a${index}=1`).join('')

const UNCLOSED = [
    ['comment', '<table><tr><td>a</td></tr></table><!-- never closed'],
    ['comment-in-cell', '<table><tr><td>a<!-- x</td></tr></table>'],
    ['declaration', '<table><tr><td>a</td></tr></table><!DOCTYPE x'],
    ['question-mark', '<table><tr><td>a</td></tr></table><?php x'],
    ['quote', '<table><tr><td title="never closed>a</td></tr></table>'],
    ['single-quote', "<table><tr><td title='never closed>a</td></tr></table>"],
    ['plaintext', '<table><tr><td>a</td></tr></table><plaintext>rest'],
    ['plaintext-in-cell', '<table><tr><td>a<plaintext>rest</td></tr></table>'],
    ['script', '<table><tr><td>a</td></tr></table><script>var x = 1'],
    ['style', '<table><tr><td>a</td></tr></table><style>td{}'],
    ['textarea', '<table><tr><td>a<textarea>x</td></tr></table>'],
    ['title', '<title>x<table><tr><td>a</td></tr></table>'],
    ['xmp', '<table><tr><td>a</td></tr></table><xmp>x'],
    ['iframe', '<table><tr><td>a</td></tr></table><iframe>x'],
    ['noembed', '<table><tr><td>a</td></tr></table><noembed>x'],
    ['noframes', '<table><tr><td>a</td></tr></table><noframes>x'],
    ['noscript', '<table><tr><td>a</td></tr></table><noscript>x'],
    ['script-close-prefix', '<table><tr><td>a</td></tr></table><script>x</scrip'],
]

export function htmlCases() {
    const cases = []
    cases.push(convert('html-entities-whatwg', table(cellRow('&ge; &le; &ne; &infin; &alpha; &check; &rArr; &hearts;', '&NotNestedGreaterGreater; &NotEqualTilde; &ThickSpace; &fjlig;', '&Aacute; &aacute; &AMP; &LT; &GT; &QUOT; &COPY; &REG;'))))
    cases.push(convert('html-entities-unknown-and-case', table(cellRow('&Amp; &Lt; &ALPHA; &gE; &notanentity; &unknown; &; &a; &1;', '&amp;amp; &amp;lt; &#38;amp;'))))
    cases.push(convert('html-entities-legacy-without-semicolon', table(cellRow('&notit; &amp &copy2 &copy &AMP &COPY &lt &gt &quot', '&Aacute &frac12x &eacute! &nbsp&nbsp &para= &notin; &notin'))))
    cases.push(convert('html-entities-legacy-longest-prefix', table(cellRow('&notanentity', '&notit', '&noti;', '&not', '&nots', '&ampere', '&ltx &gtx &quotx', '&ordmx &micro1 &shyx'))))
    cases.push(convert('html-entities-attribute-rule', table('<tr><td data-value="&notit; &amp=1 &copy1 &copy; &amp &amp. &amp; &AMP= &lt2 &lt-">a</td><td data-value="&notin &notin; &not= &not &not! &para &para2">b</td></tr>')))
    cases.push(convert('html-entities-text-and-attribute-differ', table('<tr><td data-value="x&copy=y">a</td><td>x&copy=y</td><td data-value="x&copy y">b</td><td>x&copy y</td></tr>')))
    cases.push(convert('html-entities-numeric-without-semicolon', table(cellRow('&#169 &#x41 &#X41; &#65;&#66 &#169x &#x41g &#xAbc &#x1F600 &#128512', '&#128 &#159 &#150 &#129 &#141 &#160 &#127', '&#0 &#x0; &#xD800 &#xDFFF; &#55357 &#x110000 &#1114112; &#4294967296 &#x10FFFF'))))
    cases.push(convert('html-entities-numeric-digit-cap', table(cellRow(`&#${'0'.repeat(29)}65;`, `&#${'0'.repeat(30)}65;`, `&#${'0'.repeat(31)}65;`, `&#${'0'.repeat(32)}65;`, `&#x${'0'.repeat(29)}41;`, `&#x${'0'.repeat(30)}41;`, `&#x${'0'.repeat(31)}41;`, `&#${'9'.repeat(31)} &#${'9'.repeat(32)}`))))
    cases.push(convert('html-entities-numeric-bad', table(cellRow('&#; &#x; &# &#x &#xg &#a &#-1; &#+1; & &&amp; &#&#65; &', '&name &n; &n&amp; a&b c&d; &#65 ;'))))
    cases.push(convert('html-entities-name-length-cap', table(cellRow(`&${'a'.repeat(31)}; &${'a'.repeat(32)}; &${'a'.repeat(40)}; &notit${'a'.repeat(30)}; &${'A'.repeat(33)}`))))
    cases.push(convert('html-entities-in-raw-text-and-comments', table('<tr><td>a<script>&ge;</script>b<style>&ge;</style>c<!-- &ge; -->d<textarea>&ge;</textarea>e&ge;</td></tr>')))
    cases.push(convert('html-entities-in-link-and-list', table('<tr><td data-list="a&amp;b, &ge;c, &notit; d" data-type="string">x</td><td><a href="http://x/?a=1&copy=2&amp;b=3&copy;">link &copy;</a></td></tr>')))
    cases.push(chunks('html-entities-chunk-split-reference', ['<tr><td>a&am', 'p;b</td></tr>', '<tr><td>&#16', '9</td><td>&notit</td></tr>', '<tr><td>x &']))
    cases.push(chunks('html-entities-chunk-ends-in-reference', ['<tr><td>a &amp', '<tr><td>&#x41', '<tr><td>&notit;', '<tr><td>&ge', '<tr><td>&ge;']))
    cases.push(convert('html-lone-less-than-at-end', '<table><tr><td>a</td></tr></table><'))
    cases.push(convert('html-lone-less-than-in-cell-at-end', '<table><tr><td>a<'))
    cases.push(chunks('html-lone-less-than-chunk-end', ['<tr><td>a<', '<tr><td>b < c<', '<tr><td>1<']))
    cases.push(convert('html-less-than-before-non-letter', table(cellRow('1 < 2', 'a<3', 'b<>c', 'x</ y', '<1>', '<!', '<?x'))))

    cases.push(convert('html-td-after-unclosed-inline', '<table><tr><td><b>a<td>b<td><i>c<td>d</table>'))
    cases.push(convert('html-td-after-unclosed-inline-rows', '<table><tr><td><b>a<td><span>b<tr><td><u>c<td>d</table>'))
    cases.push(convert('html-table-after-closed-row-is-sibling', '<table><tr><td>a</td></tr><table><tr><td>b</td></tr></table></table>'))
    cases.push(convert('html-table-in-cell-is-nested', '<table><tr><td>a<table><tr><td>inner</td></tr></table>b</td><td>c</td></tr></table>'))
    cases.push(convert('html-table-after-open-row-without-cell', '<table><tr><table><tr><td>b</td></tr></table></table>'))
    cases.push(chunks('html-td-outside-row-fragment', ['<td>a</td><td>b</td>', '<td>c</td><tr><td>d</td></tr>']))
    cases.push(chunks('html-th-outside-row-fragment', ['<th>a</th><th>b</th><td>c']))
    cases.push(chunks('html-td-fragment-with-table-later', ['<td>a</td><table><tr><td>b</td></tr></table>']))
    cases.push(chunks('html-tr-fragment', ['<tr><td>a</td></tr><tr><td>b</td></tr>', '<tr><td>c</td><td>d</td>']))
    cases.push(chunks('html-thead-fragment', ['<thead><tr><th>h</th></tr></thead><tbody><tr><td>1</td></tr></tbody>']))
    cases.push(chunks('html-fragment-stray-table-end', ['<tr><td>a</td></tr></table><tr><td>b</td></tr>']))
    cases.push(chunks('html-fragment-first-tag-in-comment', ['<!-- <td>x</td> --><tr><td>a</td></tr>', '<!-- <table> --><td>b</td>']))
    cases.push(chunks('html-fragment-first-tag-case-and-space', ['<TD>a</TD>', '<Tr\n><tD\t>b</tD></tR>']))
    cases.push(chunks('html-fragment-first-tag-no-terminator', ['<tdx>a</tdx><td>b</td>', '<td/>c<td>d</td>']))
    cases.push(chunks('html-fragment-in-script-before-first-tag', ['<script>"<td>"</script><tr><td>a</td></tr>']))
    cases.push(convert('html-sections-and-unclosed-cells', '<table><caption>cap</caption><thead><tr><th>h1<th>h2<tbody><tr><td>1<td>2<tfoot><tr><td>f</table>'))
    cases.push(convert('html-two-tables-one-sheet', '<table><tr><td>a</td></tr></table><p>x</p><table><tr><td>b</td></tr></table>'))
    for (const name of ['script', 'style', 'textarea', 'title', 'xmp', 'iframe', 'noembed', 'noframes', 'noscript']) {
        cases.push(convert(`html-raw-text-${name}-is-not-cell-text`, table(`<tr><td>a<${name}>hidden <td>no</td> &amp;</${name}>b</td><td>c</td></tr>`)))
    }
    cases.push(convert('html-raw-text-name-case-and-close-space', table('<tr><td>a<SCRIPT>x</SCRIPT >b<Title>t</TITLE\n>c</td></tr>')))
    cases.push(convert('html-raw-text-lookalike-close', table('<tr><td>a<script>x</scripts>y</script>b</td></tr>')))
    cases.push(convert('html-raw-text-outside-cell', table('<tr><td>a</td></tr><script>var x = "<tr><td>no</td></tr>"</script><tr><td>b</td></tr>')))

    for (const [label, html] of UNCLOSED) cases.push(failing(`html-error-unclosed-${label}`, html))
    cases.push({ name: 'html-error-unclosed-chunk-comment', error: 'Error', checkMessage: true, steps: [{ call: 'chunk', html: '<tr><td>a</td></tr>' }, { call: 'chunk', html: '<tr><td>b</td></tr><!-- x' }] })
    cases.push({ name: 'html-error-unclosed-chunk-script', error: 'Error', checkMessage: true, steps: [{ call: 'chunk', html: '<tr><td>a</td></tr><script>x' }] })
    cases.push({ name: 'html-error-unclosed-header-quote', error: 'Error', checkMessage: true, steps: [{ call: 'header', html: '<tr><th title="x>a</th></tr>' }] })
    cases.push(chunks('html-unclosed-tag-is-dropped', ['<tr><td>a</td></tr><tr><td>b</td></tr><td', '<tr><td>a</td></tr><div class=x']))
    cases.push(convert('html-comment-dashes-close-at-once', '<table><tr><td>a</td></tr></table><!-->'))
    cases.push(convert('html-closed-constructs-are-fine', table('<tr><td>a</td></tr><!-- c --><!DOCTYPE x><script>x</script><style>y</style><textarea>t</textarea><tr><td>b</td></tr>')))
    cases.push(failing('html-error-tables-nested-17', '<table><tr><td>'.repeat(17) + 'x' + '</td></tr></table>'.repeat(17)))
    cases.push(convert('html-tables-nested-16', '<table><tr><td>'.repeat(16) + 'x' + '</td></tr></table>'.repeat(16)))
    cases.push(failing('html-error-257-attributes', `<table><tr><td${attributes(257)}>a</td></tr></table>`))
    cases.push(convert('html-256-attributes', `<table><tr><td${attributes(256)}>a</td></tr></table>`))
    cases.push({ name: 'html-tag-over-1-mib-is-fine-in-the-writer', steps: [{ call: 'chunk', htmlRepeat: { before: '<tr><td title="', repeat: 'x', times: 2 * 1048576, after: '">a</td></tr>' } }] })
    cases.push(convert('html-17-sibling-tables', '<table><tr><td>1</td></tr></table>'.repeat(17)))
    cases.push(convert('html-duplicate-attributes-first-wins', '<table><tr><td data-value="first" data-value="second" colspan=2 colspan=3>a</td><td data-type="number" data-type="string">12</td></tr></table>'))
    return cases
}
