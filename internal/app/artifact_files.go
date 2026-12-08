package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/store"
)

func (a App) artifactRoot() string {
	return filepath.Join(filepath.Dir(store.Path(a.DataDir)), "artifacts")
}

func validArtifactHash(hash string) bool {
	if len(hash) != sha256.Size*2 || strings.ToLower(hash) != hash {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// openArtifactFile checks before opening so directories, symlinks and
// special files are never read as payloads. The opened handle must still
// refer to the same regular file.
func openArtifactFile(path string) (*os.File, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, Fail("invalid-path", "artifact files must be regular files: "+filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	opened, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		f.Close()
		return nil, 0, Fail("artifact-changed", "an artifact file changed while opening it")
	}
	return f, opened.Size(), nil
}

// hashArtifact copies exactly size bytes, including from a file that grows
// while it is read. The extra byte is never copied.
func hashArtifact(src io.Reader, dst io.Writer, size int64) (string, error) {
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(dst, hash), src, size); err != nil {
		if errors.Is(err, io.EOF) {
			return "", Fail("artifact-hash-mismatch", "artifact file size does not match")
		}
		return "", err
	}
	var extra [1]byte
	if _, err := io.ReadFull(src, extra[:]); !errors.Is(err, io.EOF) {
		if err != nil {
			return "", err
		}
		return "", Fail("artifact-hash-mismatch", "artifact file size does not match")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func verifyArtifact(src io.Reader, dst io.Writer, size int64, sha string) error {
	hash, err := hashArtifact(src, dst, size)
	if err == nil && hash != sha {
		return Fail("artifact-hash-mismatch", "artifact file SHA-256 does not match")
	}
	return err
}

// finishArtifactCopy verifies the copied bytes and makes them durable.
func finishArtifactCopy(src io.Reader, out *os.File, size int64, sha string) error {
	defer out.Close()
	if err := verifyArtifact(src, out, size, sha); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return out.Close()
}
