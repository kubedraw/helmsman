// Package bundles persists generated installation archives by saved project revision.
package bundles

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/api"
)

const MaxArchive = 48 << 20
const MaxBundles = 50

func checksum(body []byte) string { sum := sha256.Sum256(body); return hex.EncodeToString(sum[:]) }

// Only ordinary files with canonical relative paths are admitted to a fixed-time USTAR.
func archive(bundle api.GenerateResponse) ([]byte, error) {
	if len(bundle.Artifacts) == 0 || len(bundle.Artifacts) > 10000 {
		return nil, errors.New("invalid file count")
	}
	files := append([]api.Artifact{}, bundle.Artifacts...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	seen := map[string]bool{}
	total := 0
	valid := regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	for _, file := range files {
		if !valid.MatchString(file.Path) || path.IsAbs(file.Path) || path.Clean(file.Path) != file.Path || file.Path == "." || file.Path == ".." || len(file.Path) >= 3 && file.Path[:3] == "../" || seen[file.Path] {
			return nil, errors.New("invalid archive path")
		}
		seen[file.Path] = true
		if file.Mode != "0600" && file.Mode != "0644" && file.Mode != "0700" {
			return nil, errors.New("invalid archive mode")
		}
		content := []byte(file.Content)
		total += len(content)
		if total > 32<<20 || checksum(content) != file.Sha256 {
			return nil, errors.New("invalid archive content")
		}
		mode, _ := strconv.ParseInt(string(file.Mode), 8, 64)
		header := &tar.Header{Name: file.Path, Mode: mode, Size: int64(len(content)), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err := writer.WriteHeader(header); err != nil {
			return nil, err
		}
		if _, err := writer.Write(content); err != nil {
			return nil, err
		}
		if buffer.Len() > MaxArchive {
			return nil, errors.New("archive too large")
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	if buffer.Len() > MaxArchive {
		return nil, errors.New("archive too large")
	}
	return buffer.Bytes(), nil
}
