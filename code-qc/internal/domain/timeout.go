package domain

import (
	"fmt"
	"io/fs"
	"strings"
	"time"
)

// SpecialKind is what a special file is: a file a program that reads it may
// wait on without end, since no data or no end of it ever comes.
type SpecialKind string

// The special files a program can hang on.
const (
	SpecialNamedPipe SpecialKind = "named pipe"
	SpecialDevice    SpecialKind = "device"
	SpecialSocket    SpecialKind = "socket"
)

// SpecialKindOf is the kind of special file mode, what Lstat tells of one,
// describes, and false for a regular file, a folder or a link.
func SpecialKindOf(mode fs.FileMode) (SpecialKind, bool) {
	switch {
	case mode&fs.ModeNamedPipe != 0:
		return SpecialNamedPipe, true
	case mode&fs.ModeSocket != 0:
		return SpecialSocket, true
	case mode&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return SpecialDevice, true
	}
	return "", false
}

// SpecialFile is a special file found where a program reads.
type SpecialFile struct {
	// Path is where it lies, absolute.
	Path string
	Kind SpecialKind
}

// ProgramTimeout is a program the engine stopped because it did not finish
// within its deadline (SR-22g).
type ProgramTimeout struct {
	// Program is its name, Args the arguments it was given.
	Program string
	Args    []string
	// Deadline is how long it had.
	Deadline time.Duration
	// Special are the special files found where it reads (see
	// SpecialKindOf).
	Special []SpecialFile
}

// How much of a timeout a message shows: every value it shows comes from
// a repository, a PATH or a config that agents may write.
const (
	maxArgsShown     = 20
	maxArgShown      = 200
	maxSpecialsShown = 10
	maxPathShown     = 200
)

// Message says which program was stopped, with what arguments, after how
// long, and what to do: replace a special file it reads, when one was
// found, since that is what such a program waits on.
func (t ProgramTimeout) Message() string {
	message := fmt.Sprintf("%s did not finish within %s, so the engine stopped it and what it checks was not checked; it ran as %s",
		QuoteUntrusted(t.Program, maxArgShown), t.Deadline.Round(time.Millisecond), t.commandLine())
	if len(t.Special) == 0 {
		return message + "; no named pipe, device or socket was found among the files it was given and git's files; " +
			"if the machine was busy, run the check again, and otherwise find what the program waits on"
	}
	return message + "; " + t.specials() + ": a program that reads such a file waits on it without end, so replace each with a regular file or remove it"
}

// commandLine is the program and its arguments, each quoted and cut.
func (t ProgramTimeout) commandLine() string {
	shown := []string{QuoteUntrusted(t.Program, maxArgShown)}
	for _, arg := range t.Args[:min(len(t.Args), maxArgsShown)] {
		shown = append(shown, QuoteUntrusted(arg, maxArgShown))
	}
	if more := len(t.Args) - maxArgsShown; more > 0 {
		shown = append(shown, fmt.Sprintf("and %d more arguments", more))
	}
	return strings.Join(shown, " ")
}

// specials says which special files were found, and how many more.
func (t ProgramTimeout) specials() string {
	var found []string
	for _, special := range t.Special[:min(len(t.Special), maxSpecialsShown)] {
		found = append(found, fmt.Sprintf("%s is a %s", QuoteUntrusted(special.Path, maxPathShown), special.Kind))
	}
	if more := len(t.Special) - maxSpecialsShown; more > 0 {
		found = append(found, fmt.Sprintf("and %d more special files", more))
	}
	return strings.Join(found, ", ")
}
