package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Aureliolo/doppelgopher/internal/persist"
	"github.com/Aureliolo/doppelgopher/internal/releases"
	"github.com/gnolang/gno/gnovm/pkg/gnomod"
)

// deployCmd deploys a package through the linked Gno release's keeper. Exit 1 means the deploy gate refused it,
// and stdout then holds the first line of the reason.
func deployCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("deploy", flag.ContinueOnError)
	fs.SetOutput(stderr)

	pkg := fs.String("pkg", "", "package directory (required)")

	var deps []string

	fs.Func("dep", "package directory deployed before -pkg, repeatable", func(s string) error {
		deps = append(deps, s)

		return nil
	})

	if fs.Parse(args) != nil || *pkg == "" {
		return exitUsage
	}

	err := persist.Deploy(*pkg, deps...)

	switch {
	case err == nil:
		return 0
	case errors.Is(err, persist.ErrRefused):
		say(stdout, strings.TrimPrefix(err.Error(), persist.ErrRefused.Error()+": "))

		return exitFound
	default:
		say(stderr, err.Error())

		return exitUsage
	}
}

// releasesCmd checks a package against Gno releases. Exit 0 when it works at every ref, 1 when one breaks.
func releasesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("releases", flag.ContinueOnError)
	fs.SetOutput(stderr)

	pkg := fs.String("pkg", "", "package directory (required)")

	var deps []string

	refList := fs.String(
		"refs",
		"",
		"comma-separated Gno refs, default every ref scripts/gno-refs.sh lists",
	)
	fs.Func(
		"dep",
		"package directory deployed before -pkg at each ref, repeatable",
		func(s string) error {
			deps = append(deps, s)

			return nil
		},
	)

	summary := fs.String("summary", "", "also write the table as Markdown to this file")
	src := fs.String(
		"src",
		".",
		"root of this repository, which the per-ref binaries are built from",
	)

	if fs.Parse(args) != nil || *pkg == "" {
		say(stderr, "releases needs -pkg")

		return exitUsage
	}

	results, gno, err := checkReleases(*pkg, deps, *refList, *src, stderr)
	if err == nil && *summary != "" {
		err = os.WriteFile(*summary, []byte(releases.Markdown(gno, results)), reportMode)
	}

	if err != nil {
		say(stderr, err.Error())

		return exitUsage
	}

	_, _ = io.WriteString(stdout, releases.Table(gno, results))

	if releases.FirstBreak(results) != "" {
		return exitFound
	}

	return 0
}

func checkReleases(
	pkg string,
	deps []string,
	refList, src string,
	progress io.Writer,
) ([]releases.Result, string, error) {
	mod, err := gnomod.ParseDir(pkg)
	if err != nil {
		return nil, "", fmt.Errorf("read gnomod.toml: %w", err)
	}

	gno := mod.Gno
	if gno == "" {
		gno = "not set"
	}

	refs, err := refsFor(refList, src)
	if err != nil {
		return nil, "", err
	}

	pkg, err = filepath.Abs(pkg)
	if err != nil {
		return nil, "", fmt.Errorf("find package: %w", err)
	}

	src, err = filepath.Abs(src)
	if err != nil {
		return nil, "", fmt.Errorf("find repository: %w", err)
	}

	for i, dep := range deps {
		deps[i], err = filepath.Abs(dep)
		if err != nil {
			return nil, "", fmt.Errorf("find dep: %w", err)
		}
	}

	work, err := os.MkdirTemp("", "doppelgopher-releases-")
	if err != nil {
		return nil, "", fmt.Errorf("make work directory: %w", err)
	}

	defer func() { _ = os.RemoveAll(work) }()

	results, err := releases.CheckAll(
		&releases.Progress{
			Checker: &releases.Builder{Src: src, Work: work, Deps: deps},
			W:       progress,
		},
		pkg,
		refs,
	)

	return results, gno, err //nolint:wrapcheck // CheckAll names the ref
}

// listedRefs is the output of scripts/gno-refs.sh.
type listedRefs struct {
	Include []listedRef `json:"include"`
}

type listedRef struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// refsFor parses the -refs list, or asks scripts/gno-refs.sh for every ref when it is empty.
func refsFor(refList, src string) ([]releases.Ref, error) {
	if refList != "" {
		var refs []releases.Ref
		for name := range strings.SplitSeq(refList, ",") {
			refs = append(refs, releases.Ref{Name: name, Version: name})
		}

		return refs, nil
	}

	//nolint:gosec,noctx // a repository script
	out, err := exec.Command("bash", filepath.Join(src, "scripts", "gno-refs.sh")).Output()
	if err != nil {
		return nil, fmt.Errorf("list Gno refs: %w", err)
	}

	var listed listedRefs

	err = json.Unmarshal(out, &listed)
	if err != nil {
		return nil, fmt.Errorf("read Gno refs: %w", err)
	}

	refs := make([]releases.Ref, len(listed.Include))
	for i, r := range listed.Include {
		refs[i] = releases.Ref{Name: r.Ref, Version: r.Commit}
	}

	return masterLast(refs), nil
}

func isMaster(r releases.Ref) int {
	if r.Name == "master" {
		return 1
	}

	return 0
}

// masterLast moves master after the tagged releases, so that the first break is the oldest ref that breaks.
// gno-refs.sh sorts by name, which puts master first.
func masterLast(refs []releases.Ref) []releases.Ref {
	return slices.SortedStableFunc(slices.Values(refs), func(a, b releases.Ref) int {
		return cmp.Compare(isMaster(a), isMaster(b))
	})
}
