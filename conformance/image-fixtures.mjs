import { crc32, deflateSync } from 'node:zlib'

function u32(value) {
    const bytes = Buffer.alloc(4)
    bytes.writeUInt32BE(value >>> 0)
    return bytes
}

function chunk(type, data) {
    const body = Buffer.concat([Buffer.from(type, 'latin1'), data])
    return Buffer.concat([u32(data.length), body, u32(crc32(body))])
}

const SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])

export function colorPng(width, height, red, green = 0, blue = 0) {
    const header = Buffer.concat([u32(width), u32(height), Buffer.from([8, 2, 0, 0, 0])])
    const rowLength = 1 + width * 3
    const raw = Buffer.alloc(rowLength * height)
    for (let row = 0; row < height; row++) {
        for (let column = 0; column < width; column++) {
            const offset = row * rowLength + 1 + column * 3
            raw[offset] = red
            raw[offset + 1] = green
            raw[offset + 2] = blue
        }
    }
    return Buffer.concat([SIGNATURE, chunk('IHDR', header), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))])
}

function jpegSegment(marker, payload) {
    return [0xff, marker, (payload.length + 2) >> 8, (payload.length + 2) & 0xff, ...payload]
}

function jpegFrame(marker, width, height, components = 3, precision = 8) {
    const payload = [precision, height >> 8, height & 0xff, width >> 8, width & 0xff, components]
    for (let component = 0; component < components; component++) payload.push(component + 1, 0x11, 0)
    return jpegSegment(marker, payload)
}

export function buildJpeg(width, height, marker = 0xc0) {
    const app0 = jpegSegment(0xe0, [0x4a, 0x46, 0x49, 0x46, 0, 1, 1, 0, 0, 1, 0, 1, 0, 0])
    const dqt = jpegSegment(0xdb, [0, ...new Array(64).fill(16)])
    const scan = jpegSegment(0xda, [3, 1, 0, 2, 0x11, 3, 0x11, 0, 63, 0])
    return Buffer.from([0xff, 0xd8, ...app0, ...dqt, ...jpegFrame(marker, width, height), ...scan, 0x12, 0x34, 0xff, 0xd9])
}

export function buildGif(width, height, version = '89a') {
    return Buffer.from([
        ...Buffer.from('GIF' + version, 'latin1'),
        width & 0xff, width >> 8, height & 0xff, height >> 8,
        0x80, 0, 0, 0, 0, 0, 255, 255, 255, 0x3b,
    ])
}

export function buildFixtures() {
    const fixtures = {
        'red-60x40.png': colorPng(60, 40, 255),
        'wide-300x100.png': colorPng(300, 100, 1),
        'small-20x10.png': colorPng(20, 10, 2),
        'square-20x20.png': colorPng(20, 20, 3),
        'wide-280x10.png': colorPng(280, 10, 1),
        'square-100x100.png': colorPng(100, 100, 1),
        'wide-200x20.png': colorPng(200, 20, 4),
        'square-16x16.png': colorPng(16, 16, 9),
        'other-16x16.png': colorPng(16, 16, 10),
        'logo-80x30.png': colorPng(80, 30, 1),
        'logo-50x20.png': colorPng(50, 20, 1),
        'square-30x30.png': colorPng(30, 30, 1),
        'photo-40x20.png': colorPng(40, 20, 1),
        'tall-10x300.png': colorPng(10, 300, 5),
        'strip-1x65535.png': colorPng(1, 65535, 7),
        'tiny-4x4.png': colorPng(4, 4, 1),
        'tiny-5x5.png': colorPng(5, 5, 1),
        'tiny-5x5-b.png': colorPng(5, 5, 2),
        'tiny-1x1.png': colorPng(1, 1, 7),
        'photo-10x10.jpeg': buildJpeg(10, 10),
        'progressive-8x8.jpeg': buildJpeg(8, 8, 0xc2),
        'anim-8x8.gif': buildGif(8, 8),
        'old-5x7.gif': buildGif(5, 7, '87a'),
        'not-an-image.txt': Buffer.from('not an image'),
        'abc.txt': Buffer.from('abc'),
        'gif-header-only.bin': Buffer.from('GIF89a'),
        'webp.bin': Buffer.concat([Buffer.from('RIFF'), Buffer.alloc(4), Buffer.from('WEBPVP8 ')]),
        'svg.bin': Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"/>'),
        'lossless.jpeg': Buffer.from([0xff, 0xd8, ...jpegFrame(0xc3, 4, 4)]),
    }
    for (let width = 10; width < 15; width++) {
        for (let color = 0; color < 7; color++) fixtures[`grid-${width}-${color}.png`] = colorPng(width, 12, color)
    }
    for (let index = 0; index < 8; index++) fixtures[`distinct-${index}.png`] = colorPng(2, 2, index)
    return fixtures
}
