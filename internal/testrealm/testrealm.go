// Package testrealm writes a small realm directory for tests.
package testrealm

import (
	"os"
	"path/filepath"
	"testing"
)

const fileMode = 0o600

// Write makes a realm with the given files plus a gnomod.toml, and returns its directory.
func Write(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	files["gnomod.toml"] = "module = \"gno.land/r/demo/probe\"\ngno = \"0.9\"\n"

	for name, body := range files {
		err := os.WriteFile(filepath.Join(dir, name), []byte(body), fileMode)
		if err != nil {
			t.Fatal(err)
		}
	}

	return dir
}
