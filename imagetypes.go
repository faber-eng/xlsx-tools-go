package xlsx

import (
	"errors"
	"fmt"
	"io"
)

type ImageErrorCode string

const (
	CodeBadImage           ImageErrorCode = "BAD_IMAGE"
	CodeUnsupportedImage   ImageErrorCode = "UNSUPPORTED_IMAGE"
	CodeImageTooLarge      ImageErrorCode = "IMAGE_TOO_LARGE"
	CodeImageSource        ImageErrorCode = "IMAGE_SOURCE"
	CodeTooManyImages      ImageErrorCode = "TOO_MANY_IMAGES"
	CodeTooManyImageFiles  ImageErrorCode = "TOO_MANY_IMAGE_FILES"
	CodeImageTotalTooLarge ImageErrorCode = "IMAGE_TOTAL_TOO_LARGE"
	CodeTooManyEntries     ImageErrorCode = "TOO_MANY_ENTRIES"
)

const (
	workbookLimitCode               = "LIMIT"
	maxImageFilesOption             = 60000
	maxImageTotalBytesLimit   int64 = 4000000000
	defaultMaxImageBytes            = 16 * 1024 * 1024
	defaultMaxImages                = 100000
	defaultMaxImageFiles            = 10000
	defaultMaxImageTotalBytes       = 1024 * 1024 * 1024
	maxAltLength                    = 255
)

type ImageError struct {
	Code    ImageErrorCode
	Message string
	Err     error
}

func (e *ImageError) Error() string {
	return "xlsx: " + e.Message
}

func (e *ImageError) Unwrap() error {
	return e.Err
}

func (e *ImageError) IsSingleImage() bool {
	switch e.Code {
	case CodeBadImage, CodeUnsupportedImage, CodeImageTooLarge, CodeImageSource:
		return true
	}
	return false
}

func newImageError(code ImageErrorCode, message string, cause error) *ImageError {
	return &ImageError{Code: code, Message: message, Err: cause}
}

type WorkbookLimitError struct {
	Code    string
	Message string
}

func (e *WorkbookLimitError) Error() string {
	return "xlsx: " + e.Message
}

func newWorkbookLimitError(message string) *WorkbookLimitError {
	return &WorkbookLimitError{Code: workbookLimitCode, Message: message}
}

type ImageErrorMode string

const (
	ImageErrorSkip ImageErrorMode = "skip"
	ImageErrorStop ImageErrorMode = "error"
)

type ImageSource interface {
	imageSource()
}

type bytesSource struct {
	data []byte
}

type fileSource struct {
	path string
}

type readerSource struct {
	reader io.Reader
}

type dataURISource struct {
	uri string
}

type htmlSource struct {
	src string
}

func (*bytesSource) imageSource()   {}
func (*fileSource) imageSource()    {}
func (*readerSource) imageSource()  {}
func (*dataURISource) imageSource() {}
func (*htmlSource) imageSource()    {}

func ImageBytes(data []byte) ImageSource {
	return &bytesSource{data: data}
}

func ImageFile(path string) ImageSource {
	return &fileSource{path: path}
}

func ImageReader(reader io.Reader) ImageSource {
	return &readerSource{reader: reader}
}

func ImageDataURI(uri string) ImageSource {
	return &dataURISource{uri: uri}
}

type imageSpec struct {
	source ImageSource
	width  int
	height int
	alt    string
}

type ImageValue struct {
	spec *imageSpec
}

func Image(source ImageSource) ImageValue {
	return ImageValue{spec: &imageSpec{source: source}}
}

func (v ImageValue) WithSize(width, height int) ImageValue {
	spec := v.copySpec()
	spec.width = width
	spec.height = height
	return ImageValue{spec: spec}
}

func (v ImageValue) WithAlt(alt string) ImageValue {
	spec := v.copySpec()
	spec.alt = alt
	return ImageValue{spec: spec}
}

func (v ImageValue) copySpec() *imageSpec {
	if v.spec == nil {
		return &imageSpec{}
	}
	copied := *v.spec
	return &copied
}

type placedImage struct {
	media   int
	width   int
	height  int
	alt     string
	columns int
}

type resolvedImageOptions struct {
	tempDir            string
	maxImageBytes      int64
	maxImages          int
	maxImageFiles      int
	maxImageTotalBytes int64
	strict             bool
	resolveImage       func(src string) (ImageSource, error)
}

func resolveImageOptions(options Options) (resolvedImageOptions, error) {
	resolved := resolvedImageOptions{
		tempDir:            absolutePath(options.TempDir),
		maxImageBytes:      defaultMaxImageBytes,
		maxImages:          defaultMaxImages,
		maxImageFiles:      defaultMaxImageFiles,
		maxImageTotalBytes: defaultMaxImageTotalBytes,
		resolveImage:       options.ResolveImage,
	}
	switch options.OnImageError {
	case "", ImageErrorSkip:
	case ImageErrorStop:
		resolved.strict = true
	default:
		return resolved, errors.New(`xlsx: OnImageError must be "skip" or "error"`)
	}
	if options.MaxImageBytes != 0 {
		if options.MaxImageBytes < 1 || options.MaxImageBytes > maxImageTotalBytesLimit {
			return resolved, fmt.Errorf("xlsx: MaxImageBytes must be a whole number from 1 to %d", maxImageTotalBytesLimit)
		}
		resolved.maxImageBytes = options.MaxImageBytes
	}
	if options.MaxImages != 0 {
		if options.MaxImages < 1 {
			return resolved, errors.New("xlsx: MaxImages must be a whole number of 1 or more")
		}
		resolved.maxImages = options.MaxImages
	}
	if options.MaxImageFiles != 0 {
		if options.MaxImageFiles < 1 || options.MaxImageFiles > maxImageFilesOption {
			return resolved, fmt.Errorf("xlsx: MaxImageFiles must be a whole number from 1 to %d", maxImageFilesOption)
		}
		resolved.maxImageFiles = options.MaxImageFiles
	}
	if options.MaxImageTotalBytes != 0 {
		if options.MaxImageTotalBytes < 1 || options.MaxImageTotalBytes > maxImageTotalBytesLimit {
			return resolved, fmt.Errorf("xlsx: MaxImageTotalBytes must be a whole number from 1 to %d", maxImageTotalBytesLimit)
		}
		resolved.maxImageTotalBytes = options.MaxImageTotalBytes
	}
	return resolved, nil
}

func capAltText(alt string) string {
	return truncateUTF16(alt, maxAltLength)
}
