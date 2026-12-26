package xlsx

import (
	"errors"
	"fmt"
	"strings"
)

const (
	maxComments          = 65536
	maxCommentUnits      = 67108864
	maxCommentTextUnits  = 32767
	maxAuthorUnits       = 255
	maxAuthorsPerSheet   = 1024
	minCommentSide       = 20
	maxCommentSide       = 1000
	defaultCommentWidth  = 160
	defaultCommentHeight = 80
)

type CommentNote struct {
	text    string
	runs    []textRun
	author  string
	width   int
	height  int
	visible bool
	err     error
}

type resolvedNote struct {
	text    string
	runs    []textRun
	author  string
	units   int
	width   int
	height  int
	visible bool
}

type commentedValue struct {
	value  Value
	url    string
	linked bool
	note   *resolvedNote
	err    error
}

func Comment(text string) CommentNote {
	return CommentNote{text: strings.Clone(truncateUTF16(text, maxCommentTextUnits))}
}

func RichComment(runs ...TextRun) CommentNote {
	text, kept, err := buildRichText(runs)
	return CommentNote{text: text, runs: kept, err: err}
}

func (n CommentNote) WithAuthor(author string) CommentNote {
	n.author = strings.Clone(truncateUTF16(author, maxAuthorUnits))
	return n
}

func (n CommentNote) WithSize(width, height int) CommentNote {
	n.width, n.height = width, height
	return n
}

func (n CommentNote) Visible() CommentNote {
	n.visible = true
	return n
}

func (n CommentNote) On(value Value) Value {
	return n.attach(commentedValue{value: value})
}

func (n CommentNote) OnLink(link LinkValue) Value {
	return n.attach(commentedValue{value: link.text, url: strings.Clone(link.url), linked: true})
}

func (n CommentNote) attach(commented commentedValue) Value {
	commented.note, commented.err = n.resolve()
	if commented.value.kind == ValueComment {
		commented.value = Value{}
		commented.err = errors.New("xlsx: comment takes no image and no comment as its value. Use a text, number, date, formula, link or rich text.")
	}
	return commentValue(&commented)
}

func commentValue(commented *commentedValue) Value {
	return Value{kind: ValueComment, detail: &valueDetail{comment: commented}}
}

func noteSide(given, fallback int, name string) (int, error) {
	if given == 0 {
		return fallback, nil
	}
	if given < minCommentSide || given > maxCommentSide {
		return 0, fmt.Errorf("xlsx: The comment %s must be a number from %d to %d", name, minCommentSide, maxCommentSide)
	}
	return given, nil
}

func (n CommentNote) resolve() (*resolvedNote, error) {
	if n.err != nil {
		return nil, n.err
	}
	width, err := noteSide(n.width, defaultCommentWidth, "width")
	if err != nil {
		return nil, err
	}
	height, err := noteSide(n.height, defaultCommentHeight, "height")
	if err != nil {
		return nil, err
	}
	if n.text == "" {
		return nil, nil
	}
	return &resolvedNote{text: n.text, runs: n.runs, author: n.author, units: utf16Length(n.text), width: width, height: height, visible: n.visible}, nil
}

func (v Value) withCommented(inner Value) Value {
	commented := *v.detail.comment
	commented.value = inner
	return commentValue(&commented)
}
