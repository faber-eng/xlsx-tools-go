package xlsx

import (
	"crypto/cipher"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

const (
	imageBlockSize        = 64 * 1024
	maxCachedKeyLength    = 65536
	maxCachedKeyTotal     = 4 * 1024 * 1024
	dataURIHeadLimit      = 512
	skippedMedia          = -1
	maxEmptyReads         = 100
	spoolDirectoryPattern = "xlsx-tools-images-"
	spoolFileName         = "media"
)

var errWriterClosed = errors.New("xlsx: the writer is closed")

type mediaEntry struct {
	offset int64
	length int64
	kind   imageType
	width  uint32
	height uint32
}

type imageStore struct {
	options           resolvedImageOptions
	checkEntries      func(mediaCount int) error
	mu                sync.Mutex
	stopped           bool
	stopRequest       *atomic.Bool
	directory         string
	spool             *os.File
	end               int64
	totalBytes        int64
	media             []mediaEntry
	cipher            *spoolCipher
	starts            []spoolStart
	sealedBlock       []byte
	digests           map[[sha256.Size]byte]int
	pathCache         map[string]int
	bytesCache        map[weak.Pointer[bytesSource]]int
	uriCache          map[string]int
	cachedKeyLength   int
	htmlSources       map[string]int
	htmlSourcesLength int
	hasher            hash.Hash
	block             []byte
	skipped           int
	placements        int
	attempts          int
}

func newImageStore(options resolvedImageOptions, checkEntries func(mediaCount int) error) *imageStore {
	return &imageStore{
		options:      options,
		checkEntries: checkEntries,
		digests:      make(map[[sha256.Size]byte]int),
		pathCache:    make(map[string]int),
		bytesCache:   make(map[weak.Pointer[bytesSource]]int),
		uriCache:     make(map[string]int),
		htmlSources:  make(map[string]int),
		hasher:       sha256.New(),
	}
}

func (s *imageStore) count() int {
	return len(s.media)
}

func (s *imageStore) cancel() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
}

func (s *imageStore) cancelledLocked() bool {
	return s.stopped || s.stopRequest != nil && s.stopRequest.Load()
}

func (s *imageStore) assertActive() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelledLocked() {
		return errWriterClosed
	}
	return nil
}

func (s *imageStore) workDirectory() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workDirectoryLocked()
}

func (s *imageStore) workDirectoryLocked() (string, error) {
	if s.cancelledLocked() {
		return "", errWriterClosed
	}
	if s.directory == "" {
		directory, err := os.MkdirTemp(s.options.tempDir, spoolDirectoryPattern)
		if err != nil {
			return "", fmt.Errorf("xlsx: cannot make the temporary folder of the images: %w", err)
		}
		s.directory = directory
	}
	return s.directory, nil
}

func (s *imageStore) countAttempt() error {
	if s.attempts >= s.options.maxImages {
		return newImageError(CodeTooManyImages, fmt.Sprintf("The workbook has more than %d images. This is the maxImages limit.", s.options.maxImages), nil)
	}
	s.attempts++
	return nil
}

func (s *imageStore) rememberHTMLSource(src string, media int) {
	if len(src) > maxCachedKeyLength*3 {
		return
	}
	length := utf16Length(src)
	if length > maxCachedKeyLength || s.htmlSourcesLength+length > maxCachedKeyTotal {
		return
	}
	if len(s.htmlSources) >= s.options.maxImageFiles {
		return
	}
	s.htmlSources[src] = media
	s.htmlSourcesLength += length
}

func (s *imageStore) cached(source ImageSource) (int, bool) {
	switch value := source.(type) {
	case *bytesSource:
		media, found := s.bytesCache[weak.Make(value)]
		return media, found
	case *fileSource:
		media, found := s.pathCache[value.path]
		return media, found
	case *dataURISource:
		media, found := s.uriCache[value.uri]
		return media, found
	}
	return 0, false
}

func (s *imageStore) remember(source ImageSource, media int) {
	switch value := source.(type) {
	case *bytesSource:
		if len(s.bytesCache) < s.options.maxImageFiles {
			s.bytesCache[weak.Make(value)] = media
		}
	case *fileSource:
		s.rememberString(s.pathCache, value.path, media)
	case *dataURISource:
		s.rememberString(s.uriCache, value.uri, media)
	}
}

func (s *imageStore) rememberString(cache map[string]int, key string, media int) {
	if len(key) > maxCachedKeyLength*3 {
		return
	}
	length := utf16Length(key)
	if length > maxCachedKeyLength || s.cachedKeyLength+length > maxCachedKeyTotal {
		return
	}
	cache[key] = media
	s.cachedKeyLength += length
}

func (s *imageStore) resolve(source ImageSource, where string) (int, error) {
	media, err := s.ingestSource(source, where)
	if err != nil {
		return 0, err
	}
	s.remember(source, media)
	return media, nil
}

func (s *imageStore) readBlock(index int, offset int64, target []byte) (int, error) {
	entry := s.media[index]
	wanted := min(int64(len(target)), entry.length-offset)
	if wanted <= 0 || s.spool == nil {
		return 0, nil
	}
	read, err := s.spool.ReadAt(target[:wanted], entry.offset+offset)
	if errors.Is(err, io.EOF) && read > 0 {
		err = nil
	}
	if s.cipher != nil {
		s.cipher.streamAt(s.starts[index], offset).XORKeyStream(target[:read], target[:read])
	}
	return read, err
}

func (s *imageStore) openSpool() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.spool != nil {
		return nil
	}
	directory, err := s.workDirectoryLocked()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(directory, spoolFileName), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("xlsx: cannot open the temporary file of the images: %w", err)
	}
	s.spool = file
	return nil
}

func (s *imageStore) writeSpool(chunk []byte, position int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelledLocked() {
		return errWriterClosed
	}
	if s.spool == nil {
		return errWriterClosed
	}
	_, err := s.spool.WriteAt(chunk, position)
	return err
}

func (s *imageStore) register(digest [sha256.Size]byte, start, length int64, info imageInfo, cipherStart spoolStart) (int, error) {
	if err := s.assertActive(); err != nil {
		return 0, err
	}
	if existing, found := s.digests[digest]; found {
		return existing, nil
	}
	options := s.options
	if len(s.media)+1 > options.maxImageFiles {
		return 0, newImageError(CodeTooManyImageFiles, fmt.Sprintf("The workbook has more than %d different images. This is the maxImageFiles limit.", options.maxImageFiles), nil)
	}
	if s.totalBytes+length > options.maxImageTotalBytes {
		return 0, newImageError(CodeImageTotalTooLarge, fmt.Sprintf("The different images have more than %d bytes. This is the maxImageTotalBytes limit.", options.maxImageTotalBytes), nil)
	}
	if err := s.checkEntries(len(s.media) + 1); err != nil {
		return 0, err
	}
	s.totalBytes += length
	s.media = append(s.media, mediaEntry{offset: start, length: length, kind: info.kind, width: uint32(info.width), height: uint32(info.height)})
	s.end = start + length
	if s.cipher != nil {
		s.starts = append(s.starts, cipherStart)
	}
	index := len(s.media) - 1
	s.digests[digest] = index
	return index, nil
}

func (s *imageStore) dispose() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	var closeErr, removeErr error
	if s.spool != nil {
		closeErr = s.spool.Close()
		s.spool = nil
	}
	if s.directory != "" {
		removeErr = os.RemoveAll(s.directory)
		s.directory = ""
	}
	return errors.Join(closeErr, removeErr)
}

func (s *imageStore) ingestSource(source ImageSource, where string) (int, error) {
	ingestion, err := s.newIngest(where)
	if err != nil {
		return 0, err
	}
	switch value := source.(type) {
	case *bytesSource:
		if err := ingestion.push(value.data); err != nil {
			return 0, err
		}
	case *dataURISource:
		data, err := decodeDataURI(value.uri, s.options.maxImageBytes, where)
		if err != nil {
			return 0, err
		}
		if err := ingestion.push(data); err != nil {
			return 0, err
		}
	case *fileSource:
		if err := s.readFile(value.path, ingestion, where); err != nil {
			return 0, err
		}
	case *readerSource:
		if err := s.readStream(value.reader, ingestion, where); err != nil {
			return 0, err
		}
	default:
		return 0, newImageError(CodeImageSource, where+": the image source must be bytes, a file path, a data URI or a stream", nil)
	}
	return ingestion.finish()
}

func (s *imageStore) readStream(reader io.Reader, ingestion *ingest, where string) error {
	if reader == nil {
		return newImageError(CodeImageSource, where+": the image source must be bytes, a file path, a data URI or a stream", nil)
	}
	if s.block == nil {
		s.block = make([]byte, imageBlockSize)
	}
	emptyReads := 0
	for {
		read, readErr := reader.Read(s.block)
		if read > 0 {
			emptyReads = 0
			if err := ingestion.push(s.block[:read]); err != nil {
				return s.streamFailure(err, where)
			}
		}
		if readErr == nil {
			if read == 0 {
				emptyReads++
				if emptyReads >= maxEmptyReads {
					return s.streamFailure(io.ErrNoProgress, where)
				}
			}
			continue
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		return s.streamFailure(readErr, where)
	}
}

func (s *imageStore) streamFailure(err error, where string) error {
	if closed := s.assertActive(); closed != nil {
		return closed
	}
	var imageErr *ImageError
	if errors.As(err, &imageErr) {
		return imageErr
	}
	return newImageError(CodeImageSource, fmt.Sprintf("%s: the image stream failed: %s", where, err.Error()), err)
}

func (s *imageStore) readFile(path string, ingestion *ingest, where string) (failure error) {
	file, err := os.Open(path)
	if err != nil {
		return s.fileFailure(err, path, where)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && failure == nil {
			failure = s.fileFailure(closeErr, path, where)
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return s.fileFailure(err, path, where)
	}
	size := info.Size()
	if size > s.options.maxImageBytes {
		return newImageError(CodeImageTooLarge, fmt.Sprintf("%s: the file is %d bytes. The limit is %d bytes (maxImageBytes).", where, size, s.options.maxImageBytes), nil)
	}
	return s.readBounded(file, ingestion, path, where)
}

func (s *imageStore) readBounded(reader io.Reader, ingestion *ingest, path, where string) error {
	if s.block == nil {
		s.block = make([]byte, imageBlockSize)
	}
	limited := io.LimitReader(reader, s.options.maxImageBytes+1)
	for {
		read, readErr := limited.Read(s.block)
		if read > 0 {
			if err := ingestion.push(s.block[:read]); err != nil {
				return s.fileResult(err, path, where)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return s.fileFailure(readErr, path, where)
		}
	}
}

func (s *imageStore) fileResult(err error, path, where string) error {
	if err == nil {
		return nil
	}
	if closed := s.assertActive(); closed != nil {
		return closed
	}
	var imageErr *ImageError
	if errors.As(err, &imageErr) {
		return imageErr
	}
	return s.fileFailure(err, path, where)
}

func (s *imageStore) fileFailure(err error, path, where string) error {
	if closed := s.assertActive(); closed != nil {
		return closed
	}
	return newImageError(CodeImageSource, fmt.Sprintf("%s: cannot read the image file %q: %s", where, path, err.Error()), err)
}

type ingest struct {
	store  *imageStore
	where  string
	start  int64
	length int64
	parser imageHeaderParser

	cipherStart spoolStart
	encryption  cipher.Stream
}

func (s *imageStore) newIngest(where string) (*ingest, error) {
	if err := s.openSpool(); err != nil {
		return nil, err
	}
	s.hasher.Reset()
	ingestion := &ingest{store: s, where: where, start: s.end}
	if s.cipher == nil {
		return ingestion, nil
	}
	start, err := s.cipher.newStart()
	if err != nil {
		return nil, err
	}
	ingestion.cipherStart = start
	ingestion.encryption = s.cipher.streamAt(start, 0)
	return ingestion, nil
}

func (g *ingest) push(chunk []byte) error {
	if len(chunk) == 0 {
		return nil
	}
	g.length += int64(len(chunk))
	limit := g.store.options.maxImageBytes
	if g.length > limit {
		return newImageError(CodeImageTooLarge, fmt.Sprintf("%s: the image is more than %d bytes. This is the maxImageBytes limit.", g.where, limit), nil)
	}
	g.store.hasher.Write(chunk)
	if failure := g.parser.push(chunk); failure != nil {
		return g.headerError(failure)
	}
	position := g.start + g.length - int64(len(chunk))
	if g.encryption == nil {
		return g.store.writeSpool(chunk, position)
	}
	return g.writeEncrypted(chunk, position)
}

func (g *ingest) writeEncrypted(chunk []byte, position int64) error {
	if g.store.sealedBlock == nil {
		g.store.sealedBlock = make([]byte, imageBlockSize)
	}
	for len(chunk) > 0 {
		block := g.store.sealedBlock[:min(len(chunk), imageBlockSize)]
		g.encryption.XORKeyStream(block, chunk[:len(block)])
		if err := g.store.writeSpool(block, position); err != nil {
			return err
		}
		position += int64(len(block))
		chunk = chunk[len(block):]
	}
	return nil
}

func (g *ingest) finish() (int, error) {
	info, failure := g.parser.finish()
	if failure != nil {
		return 0, g.headerError(failure)
	}
	var digest [sha256.Size]byte
	g.store.hasher.Sum(digest[:0])
	return g.store.register(digest, g.start, g.length, info, g.cipherStart)
}

func (g *ingest) headerError(failure *imageHeaderError) error {
	return newImageError(failure.code, g.where+": "+failure.message, failure)
}

func decodeDataURI(uri string, maxImageBytes int64, where string) ([]byte, error) {
	comma := strings.IndexByte(uri, ',')
	if comma < 0 || utf16Length(uri[:comma]) >= dataURIHeadLimit {
		return nil, newImageError(CodeBadImage, where+": the data URI has no comma", nil)
	}
	if !strings.HasSuffix(strings.ToLower(uri[:comma]), ";base64") {
		return nil, newImageError(CodeBadImage, where+": the data URI must use base64", nil)
	}
	payload := uri[comma+1:]
	limit := (maxImageBytes+2)/3*4 + 4
	if int64(utf16Length(payload)) > limit {
		return nil, newImageError(CodeImageTooLarge, fmt.Sprintf("%s: the data URI is longer than the limit of %d bytes (maxImageBytes)", where, maxImageBytes), nil)
	}
	return decodeLenientBase64(payload), nil
}

var base64Values = buildBase64Values()

func buildBase64Values() [256]int8 {
	var values [256]int8
	for index := range values {
		values[index] = -1
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	for index := 0; index < len(alphabet); index++ {
		values[alphabet[index]] = int8(index)
	}
	values['-'] = 62
	values['_'] = 63
	return values
}

func decodeLenientBase64(text string) []byte {
	output := make([]byte, 0, len(text)/4*3+3)
	var accumulator uint32
	bits := 0
	for index := 0; index < len(text); index++ {
		character := text[index]
		if character == '=' {
			break
		}
		value := base64Values[character]
		if value < 0 {
			continue
		}
		accumulator = accumulator<<6 | uint32(value)
		bits += 6
		if bits >= 8 {
			bits -= 8
			output = append(output, byte(accumulator>>uint(bits)))
			accumulator &= 1<<uint(bits) - 1
		}
	}
	return output
}
