package maker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"millennium-code-qc/internal/infrastructure/tsrelease"
)

// maxUnpacked bounds what one archive may unpack to; TypeScript 4.0.2, the
// largest release listed, unpacks to 57 MB.
const maxUnpacked = 512 << 20

// checkIntegrity returns an error unless tarball's SHA-512 is the one
// integrity, a Subresource Integrity value, names.
func checkIntegrity(integrity string, tarball []byte) error {
	encoded, ok := strings.CutPrefix(integrity, "sha512-")
	if !ok || strings.ContainsAny(encoded, " \t") {
		return fmt.Errorf("the integrity %q is not one SHA-512", integrity)
	}
	want, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(want) != sha512.Size {
		return fmt.Errorf("the integrity %q is not one SHA-512", integrity)
	}
	got := sha512.Sum512(tarball)
	if !bytes.Equal(got[:], want) {
		return fmt.Errorf("the archive's SHA-512 is %s, not the %s its integrity names", base64.StdEncoding.EncodeToString(got[:]), integrity)
	}
	return nil
}

// listedFiles reads the files a release lists from tarball, a gzipped tar
// archive as npm packs it, in memory: nothing of it is written or run. An
// entry of a listed name that is not a regular file, or comes twice, is an
// error.
func listedFiles(version string, tarball []byte) (tsrelease.Release, error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return tsrelease.Release{}, fmt.Errorf("unzip: %w", err)
	}
	archive := tar.NewReader(&limitedReader{r: unzipped, left: maxUnpacked})
	release := tsrelease.Release{Version: version}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return tsrelease.Release{}, fmt.Errorf("read the archive: %w", err)
		}
		file, ok, err := listedFile(header, archive)
		if err != nil {
			return tsrelease.Release{}, err
		}
		if ok {
			release.Files = append(release.Files, file)
		}
	}
	return sorted(release)
}

// listedFile reads the entry header names, if it is a file a release lists.
func listedFile(header *tar.Header, archive io.Reader) (tsrelease.File, bool, error) {
	name, inPackage := strings.CutPrefix(header.Name, "package/")
	if !inPackage || !tsrelease.Listed(name) {
		return tsrelease.File{}, false, nil
	}
	if header.Typeflag != tar.TypeReg {
		return tsrelease.File{}, false, fmt.Errorf("%s is not a regular file in the archive", name)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, archive)
	if err != nil {
		return tsrelease.File{}, false, fmt.Errorf("read %s: %w", name, err)
	}
	file := tsrelease.File{Name: name, Size: size}
	copy(file.SHA256[:], hash.Sum(nil))
	return file, true, nil
}

// sorted sorts release's files and returns an error for a name that comes
// twice.
func sorted(release tsrelease.Release) (tsrelease.Release, error) {
	slices.SortFunc(release.Files, func(a, b tsrelease.File) int { return strings.Compare(a.Name, b.Name) })
	for i := 1; i < len(release.Files); i++ {
		if release.Files[i].Name == release.Files[i-1].Name {
			return tsrelease.Release{}, fmt.Errorf("%s comes twice in the archive", release.Files[i].Name)
		}
	}
	return release, nil
}

// limitedReader fails once more than left bytes are read, where
// io.LimitReader would end quietly and a cut archive could read as whole.
type limitedReader struct {
	r    io.Reader
	left int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, fmt.Errorf("the archive unpacks to more than %d bytes", maxUnpacked)
	}
	return n, err
}
