package selfupdate

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// extractZip copies the ck.exe entry of the zip archive to w. It writes no
// other entry, and it never uses an entry name as a path on disk. It checks
// every name in the archive first, not only the one that it reads: an archive
// with one unsafe name is not one that the release build made.
func extractZip(archive []byte, w io.Writer, name string) error {
	const want = "ck.exe"
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return fmt.Errorf("%s is not a zip file: %w", name, err)
	}
	for _, f := range zr.File {
		if badEntryName(f.Name) {
			return fmt.Errorf("%s holds an entry with an unsafe name: %q", name, f.Name)
		}
	}
	for _, f := range zr.File {
		if f.Name != want {
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("the %s entry of %s is not a regular file", want, name)
		}
		if f.UncompressedSize64 > maxBinaryBytes {
			return fmt.Errorf("the %s entry of %s is larger than %d bytes", want, name, int64(maxBinaryBytes))
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		defer func() { _ = rc.Close() }()
		// The size in the header can be false, so the limit also bounds the
		// read.
		n, err := io.Copy(w, io.LimitReader(rc, maxBinaryBytes+1))
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if n > maxBinaryBytes {
			return fmt.Errorf("the %s entry of %s is larger than %d bytes", want, name, int64(maxBinaryBytes))
		}
		if n == 0 {
			return fmt.Errorf("the %s entry of %s is empty", want, name)
		}
		return nil
	}
	return errors.New(name + " holds no " + want + " binary")
}
