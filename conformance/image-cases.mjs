const img = (fixture, extra = {}) => ({ fixture, ...extra })
const cell = (value, image, extra = {}) => ({ value, ...(image ? { image } : {}), ...extra })
const imageRow = (image, value = '') => ({ cells: [{ value }, cell('', image)] })
const rows = (...list) => ({ call: 'rows', rows: list })
const chunk = html => ({ call: 'chunk', html })
const uri = (fixture, type) => (type ? `{{uri:${fixture}|${type}}}` : `{{uri:${fixture}}}`)
const sheet = (name, options = {}) => ({ call: 'addSheet', name, ...options })

function repeatRows(count, build) {
    const result = []
    for (let index = 0; index < count; index++) result.push(build(index))
    return result
}

function htmlRows(count, src) {
    let html = ''
    for (let index = 0; index < count; index++) html += `<tr><td><img src="${src}"></td></tr>`
    return html
}

export function imageCases() {
    const cases = []
    const add = (name, steps, options, extra = {}) => cases.push({ name: `image-${name}`, ...(options ? { options } : {}), steps, ...extra })

    add('cell-png-jpeg-gif', [
        { call: 'header', html: '<tr><th>Name</th><th>Picture</th></tr>' },
        rows(imageRow(img('red-60x40.png', { alt: 'red' }), 'one'), imageRow(img('photo-10x10.jpeg')), imageRow(img('anim-8x8.gif')), imageRow(img('old-5x7.gif'))),
    ])
    add('scale-down-to-column', [rows(imageRow(img('wide-300x100.png'), 'x'), imageRow(img('small-20x10.png'), 'y'))], { columnWidths: [10, 10] })
    add('max-row-height', [rows(imageRow(img('square-100x100.png')))], { columnWidths: [60, 60], maxRowHeight: 30 })
    add('auto-width', [rows(imageRow(img('wide-280x10.png')))])
    add('auto-width-colspan-ignored', [rows({ cells: [cell('', img('wide-280x10.png'), { colspan: 2 }), { value: 'next' }] })])
    add('alignment', [rows(
        { cells: [{ value: '' }, cell('', img('square-20x20.png'), { style: { textAlign: 'left', verticalAlign: 'top' } })] },
        { cells: [{ value: '' }, cell('', img('square-20x20.png'), { style: { textAlign: 'right', verticalAlign: 'bottom' } })] },
        { cells: [{ value: '' }, cell('', img('square-20x20.png'), { style: { textAlign: 'center', verticalAlign: 'center' } })] },
        { cells: [{ value: '' }, cell('', img('square-20x20.png'))] },
    )], { columnWidths: [30, 30] })
    add('column-vertical-align', [rows({ cells: [{ value: '' }, cell('', img('square-20x20.png'))] }, { cells: [{ value: 'a' }, cell('', img('small-20x10.png'))] })],
        { columns: [{ width: 30 }, { width: 30, verticalAlign: 'bottom' }] })
    add('colspan', [rows({ cells: [cell('', img('wide-200x20.png'), { colspan: 3 })] })], { columnWidths: [10, 10, 10] })
    add('colspan-scaled', [rows({ cells: [cell('', img('wide-300x100.png'), { colspan: 2 }), { value: 'z' }] })], { columnWidths: [10, 10, 10] })
    add('rowspan', [rows({ cells: [cell('', img('red-60x40.png'), { rowspan: 2 }), { value: 'a' }] }, { cells: [{ value: 'b' }] })], { columnWidths: [20, 20] })
    add('explicit-size', [rows(
        imageRow(img('red-60x40.png', { width: 30 })),
        imageRow(img('red-60x40.png', { height: 10 })),
        imageRow(img('red-60x40.png', { width: 7, height: 9 })),
        imageRow(img('tall-10x300.png', { width: 33 })),
        imageRow(img('tiny-1x1.png', { width: 65535 })),
    )], { columnWidths: [10, 40], maxRowHeight: 409.5 })
    add('dedupe-sources', [rows(
        imageRow(img('square-16x16.png')),
        imageRow(img('square-16x16.png', { via: 'file' })),
        imageRow(img('square-16x16.png', { via: 'reader' })),
        imageRow(img('square-16x16.png', { via: 'dataUri' })),
        imageRow(img('other-16x16.png')),
        imageRow(img('square-16x16.png')),
        imageRow(img('other-16x16.png', { via: 'file' })),
    )])
    add('skip-after-bad-keeps-media', [rows(
        imageRow(img('square-16x16.png')), imageRow(img('not-an-image.txt')), imageRow(img('square-16x16.png')), imageRow(img('other-16x16.png')), imageRow(img('square-16x16.png')),
    )])
    add('skip-bad-images', [rows(
        { cells: [cell('keep', img('not-an-image.txt'))] },
        { cells: [cell('', img('abc.txt', { alt: 'alternative' }))] },
        { cells: [cell('ok', img('webp.bin'))] },
        { cells: [cell('svg', img('svg.bin', { alt: 'vector' }))] },
        { cells: [cell('', img('gif-header-only.bin', { alt: 'cut' }))] },
        { cells: [cell('lossless', img('lossless.jpeg'))] },
        { cells: [cell('file', img('missing-file.png', { via: 'file' }))] },
    )])
    add('skip-too-big', [rows(imageRow(img('square-100x100.png')), imageRow(img('square-100x100.png', { via: 'file' })), imageRow(img('square-100x100.png', { via: 'dataUri' })), imageRow(img('tiny-4x4.png')))],
        { maxImageBytes: 100 })
    add('strict-bad-image', [rows(imageRow(img('gif-header-only.bin')))], { onImageError: 'error' }, { error: 'ImageError' })
    add('strict-webp', [rows(imageRow(img('webp.bin')))], { onImageError: 'error' }, { error: 'ImageError' })
    add('strict-too-large', [rows(imageRow(img('square-100x100.png')))], { onImageError: 'error', maxImageBytes: 10 }, { error: 'ImageError' })
    add('limit-max-images', [rows(...repeatRows(4, index => imageRow(img(`distinct-${index}.png`))))], { maxImages: 3 }, { error: 'ImageError' })
    add('limit-max-image-files', [rows(...repeatRows(3, index => imageRow(img(`distinct-${index}.png`))))], { maxImageFiles: 2 }, { error: 'ImageError' })
    add('limit-total-bytes', [rows(imageRow(img('distinct-0.png')), imageRow(img('distinct-1.png')))], { maxImageTotalBytes: 100 }, { error: 'ImageError' })
    add('limit-same-image-ok', [rows(imageRow(img('distinct-1.png')), imageRow(img('distinct-1.png')), imageRow(img('distinct-1.png')))], { maxImages: 3, maxImageFiles: 1 })
    add('limit-skipped-count', [chunk(htmlRows(10, 'a.png'))], { maxImages: 3 }, { error: 'ImageError' })
    add('alt-cut-rows', [rows(imageRow(img('tiny-4x4.png', { alt: 'a'.repeat(300) })), imageRow(img('tiny-4x4.png', { alt: 'a'.repeat(254) + '\u{1F600}tail' })), imageRow(img('tiny-4x4.png', { alt: 'a'.repeat(253) + '\u{1F600}' })))])
    add('alt-cut-html', [chunk(`<tr><td><img src="${uri('tiny-4x4.png')}" alt="${'a'.repeat(254)}\u{1F600}tail"></td></tr>`)])
    add('alt-escape', [rows(imageRow(img('tiny-4x4.png', { alt: 'a & b <c> "d" \u0001 e' })))])
    add('alt-skipped-text', [chunk(`<tr><td><img src="https://example.invalid/a.png" alt="web"></td><td>text <img src="file:///etc/passwd"></td><td><img src="/etc/passwd" alt="local"></td></tr>`)])
    add('header-rows-image', [
        { call: 'header', rows: [{ cells: [cell('Logo', img('tiny-4x4.png', { alt: 'icon' })), { value: 'Name' }] }] },
        rows({ cells: [{ value: 'a' }, { value: 'b' }] }),
    ])
    add('header-html-image', [{ call: 'header', html: `<tr><th><img src="${uri('tiny-5x5.png')}" alt="icon"></th><th>Name</th></tr>` }, chunk('<tr><td>1</td><td>x</td></tr>')])
    add('addimage-logo', [
        sheet('Logo'),
        { call: 'addImage', fixture: 'logo-80x30.png', cell: 'C3', width: 40, offsetX: 4, offsetY: 6, alt: 'Company' },
        { call: 'addImage', fixture: 'not-an-image.txt', cell: 'A1' },
        { call: 'addImage', fixture: 'logo-80x30.png', cell: 'B2' },
        rows({ cells: [{ value: 'x' }] }),
    ])
    add('addimage-before-rows', [{ call: 'addImage', fixture: 'logo-50x20.png', cell: 'D1', alt: 'logo' }, { call: 'header', html: '<tr><th>Id</th><th>Name</th></tr>' }, rows(imageRow(img('square-16x16.png'), 'first'), imageRow(img('square-16x16.png'), 'second'))])
    add('addimage-edges', [
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'XFD1048576', offsetX: 65535, offsetY: 65535 },
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'A1' },
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'a2', offsetX: 5000, offsetY: 5000, width: 10, height: 12 },
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'AAA1', width: 65535, height: 1 },
    ], { columnWidths: [10] })
    add('addimage-clamp-65535', [{ call: 'addImage', fixture: 'strip-1x65535.png', cell: 'A1', width: 65535 }])
    add('cell-clamp-65535', [rows(imageRow(img('strip-1x65535.png', { width: 65535 }), 'x'))])
    add('addimage-edges-default-widths', [
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'B3', offsetX: 5000, offsetY: 5000 },
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'XFD1', offsetX: 300, offsetY: 3 },
        rows({ cells: [{ value: 'a' }, { value: 'bb' }] }),
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'B3', offsetX: 5000, offsetY: 5000 },
    ])
    add('addimage-invalid-cell', [{ call: 'addImage', fixture: 'tiny-4x4.png', cell: 'bad' }], undefined, { error: 'Error' })
    add('anchor-clamp-xfd', [
        rows({ padding: 16383, cells: [cell('x', img('square-20x20.png'))] }),
        { call: 'addImage', fixture: 'square-20x20.png', cell: 'XFD1048576', offsetX: 65535, offsetY: 65535 },
    ], { columnWidthsFill: { times: 16384, value: 8.43, last: 0.01 } })
    add('html-data-uri-sizes', [chunk(`<tr><td><img src="${uri('photo-40x20.png')}" alt="inline"></td><td><img src="${uri('photo-40x20.png')}" width="20px"></td><td><img src="${uri('photo-40x20.png')}" height="5"></td><td><img src="${uri('photo-40x20.png')}" width="7" height="9"></td></tr>`)])
    add('html-mime-ignored', [chunk(`<tr><td><img src="${uri('tiny-4x4.png', 'image/jpeg')}"></td></tr>`)])
    add('html-invalid-sides', [chunk(`<tr><td><img src="${uri('square-30x30.png')}" width="50%" height="abc"></td></tr>`), chunk(`<tr><td><img src="${uri('square-30x30.png')}" width=" 12 PX " height="0"></td><td><img src="${uri('square-30x30.png')}" width="99999" height="12 px"></td></tr>`)])
    add('html-bad-data-uris', [chunk('<tr><td><img src="data:image/png,abc" alt="a"></td><td><img src="data:image/png;base64"></td><td><img src="data:image/png;base64,AAAA" alt="c"></td></tr>')])
    add('html-nested-and-second', [chunk(`<tr><td><img src="${uri('tiny-5x5.png')}"><img src="${uri('tiny-5x5-b.png')}"></td><td><table><tr><td><img src="${uri('tiny-5x5-b.png')}"></td></tr></table></td></tr>`)])
    add('html-no-file-access', [chunk('<tr><td><img src="{{path:tiny-4x4.png}}" alt="p"></td><td><img src="file://{{path:tiny-4x4.png}}"></td></tr>')])
    add('html-resolve-image', [chunk(`<tr><td><img src="a"></td><td><img src="b"></td><td><img src="c"></td><td><img src="d" alt="dd"></td><td><img src="${uri('tiny-4x4.png')}"></td><td><img src="a"></td></tr>`)],
        { resolveImage: { a: { fixture: 'tiny-5x5.png' }, b: { uriOf: 'tiny-5x5-b.png' }, c: { throw: 'nope' }, d: null } })
    add('html-resolve-repeated', [chunk(htmlRows(100, 'a.png'))], { resolveImage: { 'a.png': { fixture: 'abc.txt' } } })
    add('html-resolve-repeated-good', [chunk(htmlRows(50, 'a.png'))], { resolveImage: { 'a.png': { fixture: 'tiny-4x4.png' } } })
    add('html-resolve-file', [chunk('<tr><td><img src="logo"></td></tr>')], { resolveImage: { logo: { file: 'logo-50x20.png' } } })
    add('html-resolve-strict', [chunk('<tr><td><img src="x"></td></tr>')], { onImageError: 'error', resolveImage: { x: { throw: 'no access' } } }, { error: 'ImageError' })
    add('html-no-resolver-strict', [chunk('<tr><td><img src="x"></td></tr>')], { onImageError: 'error' }, { error: 'ImageError' })
    add('html-colspan-image', [chunk(`<tr><td colspan="2" style="text-align:left"><img src="${uri('wide-200x20.png')}"></td><td>t</td></tr>`)], { columnWidths: [10, 10, 10] })
    add('html-style-align', [chunk(`<tr><td style="text-align:right;vertical-align:top"><img src="${uri('square-20x20.png')}"></td><td style="vertical-align:bottom"><img src="${uri('square-20x20.png')}"></td></tr>`)], { columnWidths: [30, 30] })
    add('objects-image', [{
        call: 'objects',
        objects: [
            { name: 'a', picture: { $image: { fixture: 'square-30x30.png', width: 15, alt: 'A' } } },
            { name: 'b', picture: { $image: { fixture: 'square-30x30.png' } } },
            { name: 'c', picture: { $image: { fixture: 'abc.txt', alt: 'bad' } } },
        ],
    }])
    add('objects-image-columns', [{
        call: 'objects',
        objects: [{ name: 'a', picture: { $image: { fixture: 'tiny-4x4.png' } } }],
        objectColumns: [{ key: 'name', header: 'Name' }, { key: 'picture', header: 'Picture', style: { textAlign: 'left' } }],
    }])
    add('multi-sheet', [
        sheet('One'),
        rows(imageRow(img('tiny-4x4.png'))),
        sheet('Two'),
        rows({ cells: [{ value: 'no picture' }] }),
        sheet('Three'),
        rows(imageRow(img('tiny-4x4.png')), imageRow(img('tiny-5x5.png'))),
    ])
    add('multi-sheet-first-no-image', [rows({ cells: [{ value: 'plain' }] }), sheet('Second'), rows(imageRow(img('tiny-5x5.png'), 'img')), sheet('Third'), { call: 'addImage', fixture: 'tiny-4x4.png', cell: 'A1' }])
    add('multi-sheet-widths', [
        sheet('Wide', { columnWidths: [30] }), rows(imageRow(img('wide-200x20.png'))),
        sheet('Cols', { columns: [{ width: 12 }, { width: 12, wrap: false }] }), rows({ cells: [cell('', img('wide-200x20.png')), { value: 'z' }] }),
    ])
    add('sampling-boundary', [{
        call: 'rows',
        rows: repeatRows(300, index => ({ cells: [{ value: index }, cell('', img(`grid-${10 + (index % 5)}-${index % 7}.png`, { alt: `row ${index}` }))] })),
    }], { widthSampleRows: 50 })
    add('sampling-batches', [
        ...repeatRows(30, batch => ({ call: 'rows', rows: repeatRows(7, index => ({ cells: [{ value: batch * 7 + index }, cell('', img(`grid-${10 + ((batch * 7 + index) % 5)}-${(batch * 7 + index) % 7}.png`))] })) })),
    ], { widthSampleRows: 50 })
    add('formula-and-link', [rows(
        { cells: [cell('x', img('tiny-4x4.png'), { formula: 'LEN(A1)' }), { value: 'plain' }] },
        { cells: [cell('link', img('tiny-4x4.png'), { link: 'https://example.com' }), { value: 'z' }] },
    )])
    add('text-row', [rows({ cells: [cell('left text that is long enough to wrap around the cell width a few times over', img('small-20x10.png'))] })], { columnWidths: [12] })
    add('sparse-rows-image-keeps-cell', [rows({ cells: [{ value: null }, cell(null, img('tiny-4x4.png')), { value: null }] })])
    add('none-in-workbook', [rows({ cells: [{ value: 'a' }] })])
    return cases
}
