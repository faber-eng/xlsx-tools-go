package xlsx

import "hash/crc32"

type imageType uint8

const (
	imagePNG imageType = iota
	imageJPEG
	imageGIF
)

func (t imageType) extension() string {
	switch t {
	case imageJPEG:
		return "jpeg"
	case imageGIF:
		return "gif"
	}
	return "png"
}

func (t imageType) contentType() string {
	switch t {
	case imageJPEG:
		return "image/jpeg"
	case imageGIF:
		return "image/gif"
	}
	return "image/png"
}

type imageInfo struct {
	kind   imageType
	width  int
	height int
}

type imageHeaderError struct {
	code    ImageErrorCode
	message string
}

func (e *imageHeaderError) Error() string {
	return e.message
}

const (
	messageEmpty            = "Image data is empty."
	messageUnknown          = "Image format is not recognized. Use PNG, JPEG or GIF."
	messagePNGTruncated     = "PNG data ends before the header is complete."
	messageJPEGTruncated    = "JPEG data ends before the frame header is complete."
	messageGIFTruncated     = "GIF data ends before the header is complete."
	messagePNGLength        = "PNG header chunk length is not 13."
	messagePNGChunk         = "PNG first chunk is not IHDR."
	messagePNGSize          = "PNG width and height must be from 1 to 65535."
	messagePNGDepth         = "PNG bit depth and color type do not match."
	messagePNGCompression   = "PNG compression method is not valid."
	messagePNGFilter        = "PNG filter method is not valid."
	messagePNGInterlace     = "PNG interlace method is not valid."
	messagePNGCRC           = "PNG header checksum does not match."
	messageJPEGMarker       = "JPEG marker is not valid before the frame header."
	messageJPEGNoFrame      = "JPEG scan data or end marker comes before the frame header."
	messageJPEGByte         = "JPEG marker is missing between segments."
	messageJPEGSegment      = "JPEG segment length is not valid."
	messageJPEGPrecision    = "JPEG sample precision must be 8 or 12 bits."
	messageJPEGSize         = "JPEG width and height must be at least 1."
	messageJPEGComponents   = "JPEG component count must be 1, 3 or 4."
	messageJPEGFrameLength  = "JPEG frame header length does not match the component count."
	messageGIFSize          = "GIF width and height must be at least 1."
	messageWebP             = "WebP images are not supported. Convert the image to PNG."
	messageBMP              = "BMP images are not supported. Convert the image to PNG."
	messageTIFF             = "TIFF images are not supported. Convert the image to PNG."
	messageSVG              = "SVG images are not supported. Convert the image to PNG."
	messageJPEGLossless     = "Lossless JPEG images are not supported. Save the image as a baseline or progressive JPEG."
	messageJPEGHierarchical = "Hierarchical JPEG images are not supported. Save the image as a baseline or progressive JPEG."
	messageJPEGArithmetic   = "Arithmetic-coded JPEG images are not supported. Save the image as a baseline or progressive JPEG."
)

type headerState uint8

const (
	stateStart headerState = iota
	statePNGHeader
	stateJPEGFF
	stateJPEGMarker
	stateJPEGLength
	stateJPEGSkip
	stateJPEGFrame
	stateGIFHeader
	stateDone
	stateFailed
)

type signatureFormat uint8

const (
	formatPNG signatureFormat = iota
	formatJPEG
	formatGIF
	formatWebP
	formatBMP
	formatTIFF
	formatSVG
)

const anyByte = -1

const (
	pngHeaderBytes  = 33
	pngChunkStart   = 12
	pngChunkEnd     = 29
	gifHeaderBytes  = 10
	jpegFrameBytes  = 8
	maxImageSide    = 65535
	signatureBuffer = 33
)

var imageSignatures = [...][]int{
	{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a},
	{0xff, 0xd8},
	{0x47, 0x49, 0x46, 0x38, 0x37, 0x61},
	{0x47, 0x49, 0x46, 0x38, 0x39, 0x61},
	{0x52, 0x49, 0x46, 0x46, anyByte, anyByte, anyByte, anyByte, 0x57, 0x45, 0x42, 0x50},
	{0x42, 0x4d},
	{0x49, 0x49, 0x2a, 0x00},
	{0x4d, 0x4d, 0x00, 0x2a},
	{0x3c, 0x73, 0x76, 0x67},
	{0x3c, 0x3f, 0x78, 0x6d, 0x6c},
}

var imageSignatureFormats = [...]signatureFormat{formatPNG, formatJPEG, formatGIF, formatGIF, formatWebP, formatBMP, formatTIFF, formatTIFF, formatSVG, formatSVG}

func pngDepthAllowed(depth, colorType byte) bool {
	switch colorType {
	case 0:
		return depth == 1 || depth == 2 || depth == 4 || depth == 8 || depth == 16
	case 2, 4, 6:
		return depth == 8 || depth == 16
	case 3:
		return depth == 1 || depth == 2 || depth == 4 || depth == 8
	}
	return false
}

type imageHeaderParser struct {
	state         headerState
	position      int
	skipRemaining int
	result        imageInfo
	failure       *imageHeaderError
	seen          int64
	buffer        [signatureBuffer]byte
}

func headerFailure(message string) *imageHeaderError {
	return &imageHeaderError{code: CodeBadImage, message: message}
}

func headerUnsupported(message string) *imageHeaderError {
	return &imageHeaderError{code: CodeUnsupportedImage, message: message}
}

func (p *imageHeaderParser) push(chunk []byte) *imageHeaderError {
	if p.state == stateDone {
		return nil
	}
	if p.state == stateFailed {
		return p.failure
	}
	index := 0
	for index < len(chunk) {
		if p.state == stateJPEGSkip {
			available := len(chunk) - index
			if available < p.skipRemaining {
				p.skipRemaining -= available
				p.seen += int64(available)
				return nil
			}
			index += p.skipRemaining
			p.seen += int64(p.skipRemaining)
			p.skipRemaining = 0
			p.state = stateJPEGFF
			continue
		}
		p.seen++
		failure := p.step(chunk[index])
		index++
		if failure != nil {
			p.state = stateFailed
			p.failure = failure
			return failure
		}
		if p.state == stateDone {
			return nil
		}
	}
	return nil
}

func (p *imageHeaderParser) finish() (imageInfo, *imageHeaderError) {
	if p.state == stateDone {
		return p.result, nil
	}
	if p.state == stateFailed {
		return imageInfo{}, p.failure
	}
	return imageInfo{}, headerFailure(p.truncatedMessage())
}

func (p *imageHeaderParser) truncatedMessage() string {
	if p.seen == 0 {
		return messageEmpty
	}
	switch p.state {
	case statePNGHeader:
		return messagePNGTruncated
	case stateGIFHeader:
		return messageGIFTruncated
	case stateStart:
		return p.truncatedSignature()
	}
	return messageJPEGTruncated
}

func (p *imageHeaderParser) truncatedSignature() string {
	first := p.buffer[0]
	if first == 0x89 {
		return messagePNGTruncated
	}
	if first == 0xff {
		return messageJPEGTruncated
	}
	if first == 0x47 && p.position < 6 {
		return messageGIFTruncated
	}
	return messageUnknown
}

func (p *imageHeaderParser) step(value byte) *imageHeaderError {
	switch p.state {
	case stateStart:
		return p.stepStart(value)
	case statePNGHeader:
		return p.stepPNG(value)
	case stateGIFHeader:
		return p.stepGIF(value)
	case stateJPEGFF:
		if value != 0xff {
			return headerFailure(messageJPEGByte)
		}
		p.state = stateJPEGMarker
	case stateJPEGMarker:
		return p.stepJPEGMarker(value)
	case stateJPEGLength:
		return p.stepJPEGLength(value)
	case stateJPEGFrame:
		return p.stepJPEGFrame(value)
	}
	return nil
}

func (p *imageHeaderParser) stepStart(value byte) *imageHeaderError {
	p.position++
	length := p.position
	p.buffer[length-1] = value
	partial := false
	for candidate := range imageSignatures {
		signature := imageSignatures[candidate]
		compare := min(length, len(signature))
		matches := true
		for offset := 0; offset < compare; offset++ {
			expected := signature[offset]
			if expected != anyByte && expected != int(p.buffer[offset]) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if length < len(signature) {
			partial = true
			continue
		}
		return p.recognized(imageSignatureFormats[candidate])
	}
	if !partial {
		return headerFailure(messageUnknown)
	}
	return nil
}

func (p *imageHeaderParser) recognized(format signatureFormat) *imageHeaderError {
	switch format {
	case formatPNG:
		p.state = statePNGHeader
	case formatGIF:
		p.state = stateGIFHeader
	case formatJPEG:
		p.state = stateJPEGFF
		p.position = 0
	case formatWebP:
		return headerUnsupported(messageWebP)
	case formatBMP:
		return headerUnsupported(messageBMP)
	case formatTIFF:
		return headerUnsupported(messageTIFF)
	default:
		return headerUnsupported(messageSVG)
	}
	return nil
}

func (p *imageHeaderParser) bigEndian32(offset int) uint32 {
	buffer := p.buffer[offset : offset+4]
	return uint32(buffer[0])<<24 | uint32(buffer[1])<<16 | uint32(buffer[2])<<8 | uint32(buffer[3])
}

func (p *imageHeaderParser) stepPNG(value byte) *imageHeaderError {
	p.position++
	length := p.position
	p.buffer[length-1] = value
	switch length {
	case 12:
		if p.bigEndian32(8) != 13 {
			return headerFailure(messagePNGLength)
		}
	case 16:
		if p.bigEndian32(12) != 0x49484452 {
			return headerFailure(messagePNGChunk)
		}
	case 20, 24:
		side := p.bigEndian32(length - 4)
		if side < 1 || side > maxImageSide {
			return headerFailure(messagePNGSize)
		}
	case 26:
		if !pngDepthAllowed(p.buffer[24], p.buffer[25]) {
			return headerFailure(messagePNGDepth)
		}
	case 27:
		if value != 0 {
			return headerFailure(messagePNGCompression)
		}
	case 28:
		if value != 0 {
			return headerFailure(messagePNGFilter)
		}
	case 29:
		if value > 1 {
			return headerFailure(messagePNGInterlace)
		}
	case pngHeaderBytes:
		if crc32.ChecksumIEEE(p.buffer[pngChunkStart:pngChunkEnd]) != p.bigEndian32(29) {
			return headerFailure(messagePNGCRC)
		}
		p.result = imageInfo{kind: imagePNG, width: int(p.bigEndian32(16)), height: int(p.bigEndian32(20))}
		p.state = stateDone
	}
	return nil
}

func (p *imageHeaderParser) stepGIF(value byte) *imageHeaderError {
	p.position++
	length := p.position
	p.buffer[length-1] = value
	if length < gifHeaderBytes {
		return nil
	}
	width := int(p.buffer[6]) | int(p.buffer[7])<<8
	height := int(p.buffer[8]) | int(p.buffer[9])<<8
	if width == 0 || height == 0 {
		return headerFailure(messageGIFSize)
	}
	p.result = imageInfo{kind: imageGIF, width: width, height: height}
	p.state = stateDone
	return nil
}

func (p *imageHeaderParser) stepJPEGMarker(value byte) *imageHeaderError {
	switch {
	case value == 0xff:
		return nil
	case value == 0x00 || value == 0x01 || (value >= 0xd0 && value <= 0xd8):
		return headerFailure(messageJPEGMarker)
	case value == 0xd9 || value == 0xda:
		return headerFailure(messageJPEGNoFrame)
	case value == 0xc0 || value == 0xc1 || value == 0xc2:
		p.state = stateJPEGFrame
		p.position = 0
		return nil
	case value == 0xc3:
		return headerUnsupported(messageJPEGLossless)
	case value >= 0xc5 && value <= 0xc7:
		return headerUnsupported(messageJPEGHierarchical)
	case value == 0xc9 || value == 0xca || value == 0xcb || (value >= 0xcd && value <= 0xcf):
		return headerUnsupported(messageJPEGArithmetic)
	}
	p.position = 0
	p.state = stateJPEGLength
	return nil
}

func (p *imageHeaderParser) stepJPEGLength(value byte) *imageHeaderError {
	if p.position == 0 {
		p.buffer[0] = value
		p.position = 1
		return nil
	}
	segmentLength := int(p.buffer[0])<<8 | int(value)
	if segmentLength < 2 {
		return headerFailure(messageJPEGSegment)
	}
	p.skipRemaining = segmentLength - 2
	if p.skipRemaining == 0 {
		p.state = stateJPEGFF
	} else {
		p.state = stateJPEGSkip
	}
	return nil
}

func (p *imageHeaderParser) stepJPEGFrame(value byte) *imageHeaderError {
	p.position++
	length := p.position
	p.buffer[length-1] = value
	switch length {
	case 3:
		if value != 8 && value != 12 {
			return headerFailure(messageJPEGPrecision)
		}
	case 7:
		if (int(p.buffer[3])<<8|int(p.buffer[4])) == 0 || (int(p.buffer[5])<<8|int(p.buffer[6])) == 0 {
			return headerFailure(messageJPEGSize)
		}
	case jpegFrameBytes:
		if value != 1 && value != 3 && value != 4 {
			return headerFailure(messageJPEGComponents)
		}
		if int(p.buffer[0])<<8|int(p.buffer[1]) != 8+3*int(value) {
			return headerFailure(messageJPEGFrameLength)
		}
		p.result = imageInfo{kind: imageJPEG, width: int(p.buffer[5])<<8 | int(p.buffer[6]), height: int(p.buffer[3])<<8 | int(p.buffer[4])}
		p.state = stateDone
	}
	return nil
}

func readImageHeader(data []byte) (imageInfo, *imageHeaderError) {
	var parser imageHeaderParser
	if failure := parser.push(data); failure != nil {
		return imageInfo{}, failure
	}
	return parser.finish()
}
