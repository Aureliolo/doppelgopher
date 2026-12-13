package persist

import (
	"io/fs"
	"testing"

	"github.com/gnolang/gno/tm2/pkg/sdk"
)

// TestLoadStdlibCachedSignatures checks that both keeper signatures get the stdlib directory.
func TestLoadStdlibCachedSignatures(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	var gotPath string

	loadStdlibCached(func(_ sdk.Context, p string) { gotPath = p }, sdk.Context{}, dir)

	if gotPath != dir {
		t.Errorf("string signature got %q, want %q", gotPath, dir)
	}

	var gotFS fs.FS

	loadStdlibCached(func(_ sdk.Context, f fs.FS) { gotFS = f }, sdk.Context{}, dir)

	if gotFS == nil {
		t.Fatal("fs.FS signature got nil")
	}

	_, err := fs.Stat(gotFS, ".")
	if err != nil {
		t.Errorf("fs.FS signature is not rooted at the directory: %v", err)
	}
}
