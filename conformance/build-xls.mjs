export const SECTOR_FREE = 0xffffffff
export const SECTOR_END = 0xfffffffe
export const SECTOR_FAT = 0xfffffffd
export const SECTOR_DIFAT = 0xfffffffc

export function biffRecord(id, body) {
    const record = Buffer.alloc(4 + body.length)
    record.writeUInt16LE(id, 0)
    record.writeUInt16LE(body.length, 2)
    body.copy(record, 4)
    return record
}

function needsHighBytes(text) {
    for (let index = 0; index < text.length; index++) {
        if (text.charCodeAt(index) > 255) return true
    }
    return false
}

function characterBytes(text, high) {
    return Buffer.from(text, high ? 'utf16le' : 'latin1')
}

export function xlUnicodeString(text, options = {}) {
    const high = options.high ?? needsHighBytes(text)
    const characters = characterBytes(text, high)
    const header = Buffer.alloc(options.short ? 2 : 3)
    if (options.short) {
        header.writeUInt8(text.length, 0)
        header.writeUInt8(high ? 1 : 0, 1)
    } else {
        header.writeUInt16LE(text.length, 0)
        header.writeUInt8(high ? 1 : 0, 2)
    }
    return Buffer.concat([header, characters])
}

export function bofRecord(dt, vers = 0x0600) {
    const body = Buffer.alloc(16)
    body.writeUInt16LE(vers, 0)
    body.writeUInt16LE(dt, 2)
    body.writeUInt16LE(0x0dbb, 4)
    body.writeUInt16LE(0x07cc, 6)
    return biffRecord(0x0809, body)
}

export const EOF_RECORD = biffRecord(0x000a, Buffer.alloc(0))

function cellBody(row, col, xf, extra) {
    const body = Buffer.alloc(6 + extra)
    body.writeUInt16LE(row, 0)
    body.writeUInt16LE(col, 2)
    body.writeUInt16LE(xf, 4)
    return body
}

export const cell = {
    number(row, col, value, xf = 0) {
        const body = cellBody(row, col, xf, 8)
        body.writeDoubleLE(value, 6)
        return biffRecord(0x0203, body)
    },
    rk(row, col, rk, xf = 0) {
        const body = cellBody(row, col, xf, 4)
        body.writeUInt32LE(rk >>> 0, 6)
        return biffRecord(0x027e, body)
    },
    mulRk(row, colFirst, values) {
        const body = Buffer.alloc(4 + values.length * 6 + 2)
        body.writeUInt16LE(row, 0)
        body.writeUInt16LE(colFirst, 2)
        for (let index = 0; index < values.length; index++) {
            body.writeUInt16LE(values[index].xf ?? 0, 4 + index * 6)
            body.writeUInt32LE(values[index].rk >>> 0, 6 + index * 6)
        }
        body.writeUInt16LE(colFirst + values.length - 1, body.length - 2)
        return biffRecord(0x00bd, body)
    },
    labelSst(row, col, index, xf = 0) {
        const body = cellBody(row, col, xf, 4)
        body.writeUInt32LE(index, 6)
        return biffRecord(0x00fd, body)
    },
    label(row, col, text, xf = 0) {
        return biffRecord(0x0204, Buffer.concat([cellBody(row, col, xf, 0), xlUnicodeString(text)]))
    },
    boolErr(row, col, value, isError, xf = 0) {
        const body = cellBody(row, col, xf, 2)
        body.writeUInt8(value, 6)
        body.writeUInt8(isError ? 1 : 0, 7)
        return biffRecord(0x0205, body)
    },
    formulaNumber(row, col, value, xf = 0) {
        const body = cellBody(row, col, xf, 16)
        body.writeDoubleLE(value, 6)
        return biffRecord(0x0006, body)
    },
    formulaSpecial(row, col, kind, byte = 0, xf = 0) {
        const body = cellBody(row, col, xf, 16)
        body.writeUInt8(kind, 6)
        body.writeUInt8(byte, 8)
        body.writeUInt16LE(0xffff, 12)
        return biffRecord(0x0006, body)
    },
    stringResult(text, splitAt = []) {
        const high = needsHighBytes(text)
        const cuts = [0, ...splitAt, text.length]
        const records = []
        for (let index = 0; index + 1 < cuts.length; index++) {
            const part = characterBytes(text.substring(cuts[index], cuts[index + 1]), high)
            if (index === 0) {
                const header = Buffer.alloc(3)
                header.writeUInt16LE(text.length, 0)
                header.writeUInt8(high ? 1 : 0, 2)
                records.push(biffRecord(0x0207, Buffer.concat([header, part])))
            } else {
                records.push(biffRecord(0x003c, Buffer.concat([Buffer.from([high ? 1 : 0]), part])))
            }
        }
        return records
    },
    blank(row, col, xf = 0) {
        return biffRecord(0x0201, cellBody(row, col, xf, 0))
    },
    mulBlank(row, colFirst, count) {
        const body = Buffer.alloc(4 + count * 2 + 2)
        body.writeUInt16LE(row, 0)
        body.writeUInt16LE(colFirst, 2)
        body.writeUInt16LE(colFirst + count - 1, body.length - 2)
        return biffRecord(0x00be, body)
    },
    row(row) {
        const body = Buffer.alloc(16)
        body.writeUInt16LE(row, 0)
        return biffRecord(0x0208, body)
    },
    dbcell() {
        return biffRecord(0x00d7, Buffer.alloc(4))
    }
}

export function encodeRk(value) {
    if (Number.isInteger(value) && value >= -536870912 && value <= 536870911) return ((value << 2) | 2) >>> 0
    const scaled = Math.round(value * 100)
    if (Math.abs(scaled - value * 100) < 1e-6 && scaled >= -536870912 && scaled <= 536870911) return (((scaled << 2) | 3) >>> 0)
    return undefined
}

                            
                
                  
                 
                
 

                   
                                     
                 
                
                 
 

function sstParts(entry) {
    const item = typeof entry === 'string' ? { text: entry } : entry
    const high = item.high ?? needsHighBytes(item.text)
    const runs = item.runs ?? 0
    const ext = item.ext ?? 0
    const header = Buffer.alloc(3 + (runs > 0 ? 2 : 0) + (ext > 0 ? 4 : 0))
    header.writeUInt16LE(item.text.length, 0)
    header.writeUInt8((high ? 1 : 0) | (runs > 0 ? 8 : 0) | (ext > 0 ? 4 : 0), 2)
    let offset = 3
    if (runs > 0) {
        header.writeUInt16LE(runs, offset)
        offset += 2
    }
    if (ext > 0) header.writeUInt32LE(ext, offset)
    const parts = [{ kind: 'header', bytes: header, unit: 1, high }]
    if (item.text.length > 0) parts.push({ kind: 'chars', bytes: characterBytes(item.text, high), unit: high ? 2 : 1, high })
    const skip = runs * 4 + ext
    if (skip > 0) parts.push({ kind: 'skip', bytes: Buffer.alloc(skip, 0x5a), unit: 1, high })
    return parts
}

export function sstRecords(strings, options = {}) {
    const maxBytes = options.maxRecordBytes ?? 8224
    const records = []
    let body = []
    let used = 0
    let isFirst = true
    const prefix = Buffer.alloc(8)
    prefix.writeUInt32LE(strings.length, 0)
    prefix.writeUInt32LE(strings.length, 4)
    body.push(prefix)
    used = 8
    const close = () => {
        records.push(biffRecord(isFirst ? 0x00fc : 0x003c, Buffer.concat(body)))
        isFirst = false
        body = []
        used = 0
    }
    for (let stringIndex = 0; stringIndex < strings.length; stringIndex++) {
        const isLast = stringIndex === strings.length - 1
        for (const part of sstParts(strings[stringIndex])) {
            let offset = 0
            let forced = part.kind === 'header' && isLast && options.splitInHeader !== undefined
            while (offset < part.bytes.length) {
                if (used === 0 && part.kind === 'chars') {
                    body.push(Buffer.from([part.high ? 1 : 0]))
                    used = 1
                }
                let room = maxBytes - used
                if (part.kind === 'chars') room -= room % part.unit
                if (forced) {
                    room = Math.min(room, options.splitInHeader)
                    forced = false
                }
                if (room <= 0) {
                    close()
                    continue
                }
                const take = Math.min(room, part.bytes.length - offset)
                body.push(part.bytes.subarray(offset, offset + take))
                used += take
                offset += take
                if (offset < part.bytes.length) close()
            }
        }
    }
    if (used > 0) close()
    return records
}

                               
                
                     
                      
                    
                     
 

                          
                          
                  
                                            
                        
                            
                      
                      
                        
                           
 

function boundSheet(sheet, offset) {
    const head = Buffer.alloc(6)
    head.writeUInt32LE(offset, 0)
    head.writeUInt8(sheet.state ?? 0, 4)
    head.writeUInt8(sheet.dt ?? 0, 5)
    return biffRecord(0x0085, Buffer.concat([head, xlUnicodeString(sheet.name, { short: true })]))
}

function sheetBofType(sheet) {
    if (sheet.bofType !== undefined) return sheet.bofType
    return sheet.dt === 2 ? 0x0020 : sheet.dt === 1 ? 0x0040 : 0x0010
}

function xfRecord(format) {
    const body = Buffer.alloc(20)
    body.writeUInt16LE(format, 2)
    return biffRecord(0x00e0, body)
}

function globalsRecords(spec, offsets) {
    const records = [bofRecord(0x0005, spec.biffVersion ?? 0x0600)]
    if (spec.filepass) records.push(biffRecord(0x002f, Buffer.alloc(54)))
    const codepage = Buffer.alloc(2)
    codepage.writeUInt16LE(0x04b0, 0)
    records.push(biffRecord(0x0042, codepage))
    const dateMode = Buffer.alloc(2)
    dateMode.writeUInt16LE(spec.date1904 ? 1 : 0, 0)
    records.push(biffRecord(0x0022, dateMode))
    const formats = []
    for (const format of spec.formats ?? []) {
        const id = Buffer.alloc(2)
        id.writeUInt16LE(format.id, 0)
        formats.push(biffRecord(0x041e, Buffer.concat([id, xlUnicodeString(format.code)])))
    }
    if (!spec.formatsAfterXf) records.push(...formats)
    const xfFormats = spec.xfFormats ?? new Array(16).fill(0)
    for (const format of xfFormats) records.push(xfRecord(format))
    if (spec.formatsAfterXf) records.push(...formats)
    for (const extra of spec.extraGlobals ?? []) records.push(extra)
    for (let index = 0; index < spec.sheets.length; index++) records.push(boundSheet(spec.sheets[index], offsets[index]))
    if (spec.sst !== undefined) {
        records.push(...spec.sst)
        records.push(biffRecord(0x00ff, Buffer.alloc(6)))
    }
    records.push(EOF_RECORD)
    return records
}

export function buildWorkbookStream(spec) {
    const placeholder = new Array(spec.sheets.length).fill(0)
    let globalsLength = 0
    for (const record of globalsRecords(spec, placeholder)) globalsLength += record.length
    const offsets = []
    const sheetBuffers = []
    let position = globalsLength
    for (const sheet of spec.sheets) {
        if (sheet.dt === 6) {
            offsets.push(0)
            continue
        }
        offsets.push(position)
        const buffer = Buffer.concat([bofRecord(sheetBofType(sheet), 0x0600), ...sheet.records, EOF_RECORD])
        sheetBuffers.push(buffer)
        position += buffer.length
    }
    return Buffer.concat([...globalsRecords(spec, offsets), ...sheetBuffers])
}

                                
                
                
                    
 

                             
                   
                            
                              
                                
    
                               
 

                          
                
                
                 
                
                
                 
                 
 

function directoryBuffer(entries, sectorSize) {
    const perSector = sectorSize / 128
    const count = Math.ceil(entries.length / perSector) * perSector
    const buffer = Buffer.alloc(count * 128)
    for (let index = 0; index < count; index++) {
        const offset = index * 128
        const entry = entries[index]
        if (entry === undefined) {
            buffer.writeUInt32LE(SECTOR_FREE, offset + 68)
            buffer.writeUInt32LE(SECTOR_FREE, offset + 72)
            buffer.writeUInt32LE(SECTOR_FREE, offset + 76)
            continue
        }
        buffer.write(entry.name, offset, 'utf16le')
        buffer.writeUInt16LE((entry.name.length + 1) * 2, offset + 64)
        buffer.writeUInt8(entry.type, offset + 66)
        buffer.writeUInt8(1, offset + 67)
        buffer.writeUInt32LE(entry.left, offset + 68)
        buffer.writeUInt32LE(entry.right, offset + 72)
        buffer.writeUInt32LE(entry.child, offset + 76)
        buffer.writeUInt32LE(entry.start, offset + 116)
        buffer.writeUInt32LE(entry.size % 4294967296, offset + 120)
        buffer.writeUInt32LE(Math.floor(entry.size / 4294967296), offset + 124)
    }
    return buffer
}

function interleavedOrder(first, count) {
    const half = Math.ceil(count / 2)
    const order = []
    for (let index = 0; index < count; index++) order.push(index % 2 === 0 ? first + index / 2 : first + half + (index - 1) / 2)
    return order
}

function sectorsFor(bytes, sectorSize) {
    return Math.ceil(bytes / sectorSize)
}

export function buildCfb(streams, options = {}) {
    const version = options.version ?? 3
    const sectorSize = version === 3 ? 512 : 4096
    const minimum = options.minimumStreamSize ?? 4096
    const data = streams.map(stream => {
        const padded = (stream.name === 'Workbook' || stream.name === 'Book') && stream.data.length < minimum
        return padded ? Buffer.concat([stream.data, Buffer.alloc(minimum - stream.data.length)]) : stream.data
    })

    const storages = []
    for (const stream of streams) {
        if (stream.storage !== undefined && !storages.includes(stream.storage)) storages.push(stream.storage)
    }
    const entryCount = 1 + streams.length + storages.length
    const directorySectors = sectorsFor(entryCount * 128, sectorSize)

    const miniIndexes = []
    const regularIndexes = []
    for (let index = 0; index < streams.length; index++) (data[index].length < 4096 ? miniIndexes : regularIndexes).push(index)
    let miniStreamLength = 0
    for (const index of miniIndexes) miniStreamLength += sectorsFor(data[index].length, 64) * 64
    const miniSectorTotal = miniStreamLength / 64
    const miniFatSectors = sectorsFor(miniSectorTotal * 4, sectorSize)
    const miniContainerSectors = sectorsFor(miniStreamLength, sectorSize)
    let regularSectors = 0
    for (const index of regularIndexes) regularSectors += sectorsFor(data[index].length, sectorSize)

    const base = directorySectors + miniFatSectors + miniContainerSectors + regularSectors
    const entriesPerSector = sectorSize / 4
    let fatSectors = 1
    let difatSectors = 0
    for (;;) {
        difatSectors = fatSectors > 109 ? Math.ceil((fatSectors - 109) / (entriesPerSector - 1)) : 0
        const needed = Math.ceil((base + fatSectors + difatSectors) / entriesPerSector)
        if (needed <= fatSectors) break
        fatSectors = needed
    }
    const total = base + fatSectors + difatSectors
    const fat = new Uint32Array(fatSectors * entriesPerSector).fill(SECTOR_FREE)
    const image = Buffer.alloc(total * sectorSize)

    let next = 0
    const fatFirst = next
    for (let index = 0; index < fatSectors; index++) fat[next++] = SECTOR_FAT
    const difatFirst = difatSectors > 0 ? next : SECTOR_END
    for (let index = 0; index < difatSectors; index++) fat[next++] = SECTOR_DIFAT

    const place = (bytes, reverse) => {
        const count = Math.max(1, sectorsFor(bytes.length, sectorSize))
        const first = next
        next += count
        const order = []
        for (let index = 0; index < count; index++) order.push(reverse ? first + count - 1 - index : first + index)
        if (options.interleaveSectors) {
            const interleaved = interleavedOrder(first, count)
            for (let index = 0; index < count; index++) order[index] = interleaved[index]
        }
        for (let index = 0; index < count; index++) {
            const sector = order[index]
            fat[sector] = index + 1 < count ? order[index + 1] : SECTOR_END
            bytes.copy(image, sector * sectorSize, index * sectorSize, Math.min(bytes.length, (index + 1) * sectorSize))
        }
        return order[0]
    }

    const entries = [{ name: 'Root Entry', type: 5, start: SECTOR_END, size: miniStreamLength, left: SECTOR_FREE, right: SECTOR_FREE, child: SECTOR_FREE }]
    for (let index = 0; index < streams.length; index++) {
        entries.push({ name: streams[index].name, type: 2, start: SECTOR_END, size: data[index].length, left: SECTOR_FREE, right: SECTOR_FREE, child: SECTOR_FREE })
    }
    const storageEntryIndex = (name) => 1 + streams.length + storages.indexOf(name)
    for (const storage of storages) entries.push({ name: storage, type: 1, start: 0, size: 0, left: SECTOR_FREE, right: SECTOR_FREE, child: SECTOR_FREE })
    const chain = (members) => {
        for (let index = 0; index + 1 < members.length; index++) entries[members[index]].right = members[index + 1]
        return members.length > 0 ? members[0] : SECTOR_FREE
    }
    const rootMembers = []
    const storageMembers = new Map ()
    for (let index = 0; index < streams.length; index++) {
        const storage = streams[index].storage
        if (storage === undefined) {
            rootMembers.push(1 + index)
        } else {
            if (!storageMembers.has(storage)) storageMembers.set(storage, [])
            ;(storageMembers.get(storage)).push(1 + index)
        }
    }
    for (const storage of storages) rootMembers.push(storageEntryIndex(storage))
    for (const [storage, members] of storageMembers) entries[storageEntryIndex(storage)].child = chain(members)
    entries[0].child = chain(rootMembers)

    const directoryFirstPlaceholder = next
    next += directorySectors
    const miniFatFirst = miniFatSectors > 0 ? next : SECTOR_END
    next += miniFatSectors
    const miniContainerFirst = miniContainerSectors > 0 ? next : SECTOR_END
    next += miniContainerSectors

    const miniFat = new Uint32Array(Math.max(miniFatSectors * entriesPerSector, 1)).fill(SECTOR_FREE)
    const mini = Buffer.alloc(miniStreamLength)
    let miniNext = 0
    for (const index of miniIndexes) {
        const count = sectorsFor(data[index].length, 64)
        entries[1 + index].start = miniNext
        for (let part = 0; part < count; part++) miniFat[miniNext + part] = part + 1 < count ? miniNext + part + 1 : SECTOR_END
        data[index].copy(mini, miniNext * 64)
        miniNext += count
    }
    if (miniContainerSectors > 0) {
        const containerOrder = options.interleaveSectors ? interleavedOrder(miniContainerFirst, miniContainerSectors) : undefined
        for (let index = 0; index < miniContainerSectors; index++) {
            const sector = containerOrder ? containerOrder[index] : miniContainerFirst + index
            const following = containerOrder ? containerOrder[index + 1] : sector + 1
            fat[sector] = index + 1 < miniContainerSectors ? following : SECTOR_END
            mini.copy(image, sector * sectorSize, index * sectorSize, Math.min(mini.length, (index + 1) * sectorSize))
        }
        entries[0].start = containerOrder ? containerOrder[0] : miniContainerFirst
    }
    for (let index = 0; index < miniFatSectors; index++) {
        const sector = miniFatFirst + index
        fat[sector] = index + 1 < miniFatSectors ? sector + 1 : SECTOR_END
        for (let item = 0; item < entriesPerSector; item++) {
            const value = miniFat[index * entriesPerSector + item]
            image.writeUInt32LE(value === undefined ? SECTOR_FREE : value, sector * sectorSize + item * 4)
        }
    }
    let usedEnd = 0
    for (const index of regularIndexes) {
        entries[1 + index].start = place(data[index], options.reverseSectors === true)
        usedEnd = (next - 1) * sectorSize + (data[index].length % sectorSize === 0 ? sectorSize : data[index].length % sectorSize)
    }
    const directory = directoryBuffer(entries, sectorSize)
    for (let index = 0; index < directorySectors; index++) {
        const sector = directoryFirstPlaceholder + index
        fat[sector] = index + 1 < directorySectors ? sector + 1 : SECTOR_END
        directory.copy(image, sector * sectorSize, index * sectorSize, (index + 1) * sectorSize)
    }

    for (let index = 0; index < fat.length; index++) image.writeUInt32LE(fat[index], Math.floor(index / entriesPerSector) * sectorSize + (index % entriesPerSector) * 4)

    const header = Buffer.alloc(sectorSize)
    Buffer.from([0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1]).copy(header, 0)
    header.writeUInt16LE(0x003e, 24)
    header.writeUInt16LE(version, 26)
    header.writeUInt16LE(0xfffe, 28)
    header.writeUInt16LE(version === 3 ? 9 : 12, 30)
    header.writeUInt16LE(6, 32)
    header.writeUInt32LE(version === 4 ? directorySectors : 0, 40)
    header.writeUInt32LE(fatSectors, 44)
    header.writeUInt32LE(directoryFirstPlaceholder, 48)
    header.writeUInt32LE(4096, 56)
    header.writeUInt32LE(miniFatFirst, 60)
    header.writeUInt32LE(miniFatSectors, 64)
    header.writeUInt32LE(difatFirst, 68)
    header.writeUInt32LE(difatSectors, 72)
    for (let index = 0; index < 109; index++) header.writeUInt32LE(index < fatSectors ? fatFirst + index : SECTOR_FREE, 76 + index * 4)
    for (let index = 0; index < difatSectors; index++) {
        const sector = difatFirst + index
        for (let item = 0; item < entriesPerSector - 1; item++) {
            const fatIndex = 109 + index * (entriesPerSector - 1) + item
            image.writeUInt32LE(fatIndex < fatSectors ? fatFirst + fatIndex : SECTOR_FREE, sector * sectorSize + item * 4)
        }
        image.writeUInt32LE(index + 1 < difatSectors ? sector + 1 : SECTOR_END, sector * sectorSize + sectorSize - 4)
    }
    const file = Buffer.concat([header, image])
    if (options.truncateLastSector && regularIndexes.length > 0) return file.subarray(0, sectorSize + usedEnd)
    return file
}

export function buildXls(spec, options = {}) {
    return buildCfb([{ name: 'Workbook', data: buildWorkbookStream(spec) }], options)
}

export function cfbLayout(file) {
    const sectorSize = 1 << file.readUInt16LE(30)
    const count = file.readUInt32LE(44)
    const fatSectors = []
    for (let index = 0; index < Math.min(count, 109); index++) fatSectors.push(file.readUInt32LE(76 + index * 4))
    return { sectorSize, fatSectors, directoryStart: file.readUInt32LE(48) }
}

export function patchUint32(file, offset, value) {
    const copy = Buffer.from(file)
    copy.writeUInt32LE(value >>> 0, offset)
    return copy
}
