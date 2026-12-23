package livehandoff

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"

	"github.com/Wei-Shaw/sub2api/migrations"
)

// Bump ABI when a release needs a new supervisor, environment or runtime image.
const ABI = 1

type Manifest struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Schema  string `json:"schema"`
	ABI     int    `json:"abi"`
}

func WriteManifest(out io.Writer, version, commit string) error {
	h := sha256.New()
	err := fs.WalkDir(migrations.FS, ".", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		data, err := migrations.FS.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %x\n", path, sha256.Sum256(data))
		return nil
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(Manifest{version, commit, fmt.Sprintf("%x", h.Sum(nil)), ABI})
}
