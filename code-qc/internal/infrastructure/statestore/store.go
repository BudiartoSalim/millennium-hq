// Package statestore keeps the hooks' small counters in files. It lives in
// the plugin's data directory, which hooks reach (they run outside the
// sandbox) and sandboxed agents cannot write. Its fallback in the shared
// temporary directory is checked before it is used, and every file is
// reached through the directory opened, so the folder cannot be swapped
// between the check and the use. It also decides where the engine's other
// private files, the test reports, go (PrivateLocations), in the same order
// of places.
package statestore

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"millennium-code-qc/internal/domain"
	"millennium-code-qc/internal/infrastructure/strictfile"
)

// maxCounterBytes bounds a counter file: a number.
const maxCounterBytes = 64

// Store counts per key in one directory.
type Store struct {
	dir   string
	place domain.StateFolderPlace
	// ownersChecked, owner and euid read who owns a directory and who the
	// engine runs as (see owner_unix.go); tests replace them.
	ownersChecked bool
	owner         func(fs.FileInfo) (int, bool)
	euid          func() int
}

// New returns a store in dir, created on first use; place says whether dir
// is the fallback in the shared temporary directory, which is checked.
func New(dir string, place domain.StateFolderPlace) *Store {
	return &Store{dir: dir, place: place, ownersChecked: ownersChecked, owner: fileOwner, euid: os.Geteuid}
}

// Increment adds one to key's count and returns the new value.
func (s *Store) Increment(key string) (int, error) {
	root, err := s.open(createFolder)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	name := counterName(key)
	count := 0
	data, err := readCounter(root, name)
	switch {
	case err == nil:
		if count, err = strconv.Atoi(strings.TrimSpace(string(data))); err != nil {
			return 0, fmt.Errorf("unreadable counter %s in %s: %w; remove that file", name, s.dir, err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return 0, fmt.Errorf("read the counter %s in %s: %w; remove that file", name, s.dir, err)
	}
	count++
	if err := write(root, name, strconv.Itoa(count)); err != nil {
		return 0, fmt.Errorf("write counter in %s: %w", s.dir, err)
	}
	return count, nil
}

// Reset forgets key's count. Without a count to forget it writes nothing,
// and creates no folder: a Stop that passes leaves the disk as it was
// (SR-22f2, U-12).
func (s *Store) Reset(key string) error {
	root, err := s.open(existingFolder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(counterName(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("reset counter: %w", err)
	}
	return nil
}

// folderUse is whether opening the state folder creates it.
type folderUse int

const (
	// createFolder creates a missing folder.
	createFolder folderUse = iota
	// existingFolder leaves a missing folder missing: the error wraps
	// fs.ErrNotExist.
	existingFolder
)

// open opens the state folder, creating it first when use says so. A
// folder chosen by the user or the harness is used as it is; any other
// place is the shared fallback, and checked.
func (s *Store) open(use folderUse) (*os.Root, error) {
	if s.place != domain.StateFolderChosen {
		return s.openShared(use)
	}
	if use == createFolder {
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return nil, fmt.Errorf("create state directory: %w", err)
		}
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, fmt.Errorf("open state directory: %w", err)
	}
	return root, nil
}

// openShared creates the fallback folder owner-only when use says so, its
// parents unchecked (the temporary directory), opens it, and trusts the
// opened directory only as the user's own, not a link, writable by no one
// else.
func (s *Store) openShared(use folderUse) (*os.Root, error) {
	if !s.ownersChecked {
		return nil, s.untrusted(domain.StateFolderFacts{})
	}
	if use == createFolder {
		if err := os.Mkdir(s.dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("create state directory: %w", err)
		}
	}
	inspected, err := os.Lstat(s.dir)
	if err != nil {
		return nil, fmt.Errorf("inspect state directory: %w", err)
	}
	if !inspected.IsDir() {
		return nil, s.untrusted(domain.StateFolderFacts{OwnersChecked: true, Link: inspected.Mode()&fs.ModeSymlink != 0})
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, fmt.Errorf("open state directory: %w", err)
	}
	opened, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("inspect state directory: %w", err)
	}
	facts := s.facts(opened)
	facts.Replaced = !os.SameFile(inspected, opened)
	if facts.Problem() != "" {
		root.Close()
		return nil, s.untrusted(facts)
	}
	return root, nil
}

// facts is what the opened directory says of the fallback folder, whose
// last component Lstat showed as a directory, not a link.
func (s *Store) facts(opened fs.FileInfo) domain.StateFolderFacts {
	owner, known := s.owner(opened)
	return domain.StateFolderFacts{
		OwnersChecked:  s.ownersChecked && known,
		Directory:      opened.IsDir(),
		OwnedByUser:    owner == s.euid(),
		SharedWritable: opened.Mode().Perm()&0o022 != 0,
	}
}

func (s *Store) untrusted(facts domain.StateFolderFacts) error {
	return errors.New(domain.UntrustedStateFolder(s.dir, facts.Problem()))
}

// readCounter reads a counter, bounded, through the strict reader: a
// counter that is a link, a named pipe or anything but a regular file is
// refused at once, never followed or waited on (SR-22f3).
func readCounter(root *os.Root, name string) ([]byte, error) {
	return strictfile.ReadRegularIn(root, name, maxCounterBytes)
}

// write replaces the file atomically, so a parallel hook never reads half.
func write(root *os.Root, name, value string) error {
	tmp := ".tmp-" + randomName()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(value)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	if err := root.Rename(tmp, name); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}

// counterName hashes the key: session and agent ids come from hook input
// and are never used as file names directly.
func counterName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16]) + ".count"
}

// randomName is 64 random bits, in hex, for a temporary file no parallel
// hook picks too.
func randomName() string {
	b := make([]byte, 8)
	// crypto/rand.Read never returns an error; it crashes the program
	// instead, since Go 1.24.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
