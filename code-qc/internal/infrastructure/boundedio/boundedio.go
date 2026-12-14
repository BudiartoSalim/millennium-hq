// Package boundedio bounds what the engine keeps of a command's output. A
// repository, or a tool it configures, decides how much a command prints,
// so no buffer the engine fills from one may grow without limit.
package boundedio

import (
	"bytes"
	"errors"
	"fmt"
)

// Mode is what a Buffer does with output past its limit.
type Mode string

// The modes. Output the engine parses uses Refuse: a parse of the first
// part of an output can read as a different answer (a list cut short, a
// JSON object missing names), so an overflow must be an error. KeepHead is
// for output only shown to people, such as a helper's stderr in an error
// message.
const (
	// Refuse fails the write that would pass the limit, which closes the
	// pipe, so the command stops instead of filling memory, and makes
	// Bytes an error.
	Refuse Mode = "refuse"
	// KeepHead keeps the first limit bytes and discards the rest, accepting
	// every write so the command runs on.
	KeepHead Mode = "keep-head"
)

// Modes lists every mode.
func Modes() []Mode { return []Mode{Refuse, KeepHead} }

// ErrLimit is the error of output past a Refuse buffer's limit.
var ErrLimit = errors.New("output limit exceeded")

// Buffer keeps at most limit bytes of what is written to it, as its mode
// says. It is an io.Writer for exec.Cmd's Stdout or Stderr.
type Buffer struct {
	buf      bytes.Buffer
	limit    int
	mode     Mode
	exceeded bool
}

// New returns an empty buffer. A mode other than KeepHead refuses, so a
// mistyped mode fails closed.
func New(limit int, mode Mode) *Buffer { return &Buffer{limit: limit, mode: mode} }

// Write keeps p, or as much of it as the mode allows.
func (b *Buffer) Write(p []byte) (int, error) {
	room := b.limit - b.buf.Len()
	if len(p) <= room {
		return b.buf.Write(p)
	}
	b.exceeded = true
	if b.mode != KeepHead {
		return 0, ErrLimit
	}
	b.buf.Write(p[:max(room, 0)])
	return len(p), nil
}

// Bytes is what was written: an error wrapping ErrLimit when a Refuse
// buffer's output passed the limit, never the part kept.
func (b *Buffer) Bytes() ([]byte, error) {
	if b.exceeded && b.mode != KeepHead {
		return nil, fmt.Errorf("printed more than %d bytes: %w", b.limit, ErrLimit)
	}
	return b.buf.Bytes(), nil
}

// String is what was kept, for messages: the head of a KeepHead buffer's
// output, or a Refuse buffer's output up to the write that passed the
// limit.
func (b *Buffer) String() string { return b.buf.String() }
