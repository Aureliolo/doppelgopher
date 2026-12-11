package persist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/gnolang/gno/gnovm/pkg/gnolang"
	"github.com/gnolang/gno/tm2/pkg/std"
)

const (
	gnoModulePath = "github.com/gnolang/gno"
	avlPath       = "gno.land/p/nt/avl/v0"
)

var errNoGno = errors.New("binary was built without the " + gnoModulePath + " module")

// toolchain is the linked Gno module: its release, and the stdlib and package sources it ships.
type toolchain struct {
	ref         string
	commit      string
	stdlibDir   string
	examplesDir string
	avl         []*std.MemFile
}

// loadToolchain reads the linked Gno release from the build info and finds its sources in the module cache.
func loadToolchain() (*toolchain, error) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil, errNoGno
	}

	for _, dep := range info.Deps {
		if dep.Path != gnoModulePath {
			continue
		}

		if dep.Replace != nil {
			return nil, fmt.Errorf("%w: replaced by %s", errNoGno, dep.Replace.Path)
		}

		return toolchainFor(dep.Version)
	}

	return nil, errNoGno
}

func toolchainFor(version string) (*toolchain, error) {
	out, err := exec.CommandContext(context.Background(), "go", "env", "GOMODCACHE").Output()
	if err != nil {
		return nil, fmt.Errorf("find module cache: %w", err)
	}

	modCache := strings.TrimSpace(string(out))
	dir := filepath.Join(modCache, filepath.FromSlash(gnoModulePath)+"@"+version)

	commit, err := moduleCommit(modCache, version)
	if err != nil {
		return nil, err
	}

	avl, err := gnolang.ReadMemPackage(
		filepath.Join(dir, "examples", filepath.FromSlash(avlPath)),
		avlPath,
		gnolang.MPUserProd,
	)
	if err != nil {
		return nil, fmt.Errorf("read avl package: %w", err)
	}

	return &toolchain{
		ref:         version,
		commit:      commit,
		stdlibDir:   filepath.Join(dir, "gnovm", "stdlibs"),
		examplesDir: filepath.Join(dir, "examples"),
		avl:         avl.Files,
	}, nil
}

type moduleInfo struct {
	Origin moduleOrigin `json:"origin"`
}

type moduleOrigin struct {
	Hash string `json:"hash"`
}

// moduleCommit returns the git commit the module version was resolved to, as recorded by the Go module cache.
func moduleCommit(modCache, version string) (string, error) {
	path := filepath.Join(
		modCache,
		"cache",
		"download",
		filepath.FromSlash(gnoModulePath),
		"@v",
		version+".info",
	)

	data, err := os.ReadFile(path) //nolint:gosec // built from the module cache directory
	if err != nil {
		return "", fmt.Errorf("read module origin: %w", err)
	}

	var info moduleInfo

	err = json.Unmarshal(data, &info)
	if err != nil {
		return "", fmt.Errorf("parse module origin: %w", err)
	}

	return info.Origin.Hash, nil
}
