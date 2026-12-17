package persist

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gnolang/gno/gnovm/pkg/gnolang"
	"github.com/gnolang/gno/gnovm/pkg/gnomod"
	"github.com/gnolang/gno/tm2/pkg/crypto"
	"github.com/gnolang/gno/tm2/pkg/sdk"
	"github.com/gnolang/gno/tm2/pkg/std"
)

// ErrRefused wraps the reason when the keeper's deploy gate turns a package away.
var ErrRefused = errors.New("deploy refused")

// Deploy adds the package in dir to a fresh in-process keeper of the linked Gno release, the way a deploy
// transaction does. The packages it imports from the release's examples go in first, then each dep in order.
// A refused dep is reported with its directory. Chain deps are packages the chain already holds, which are admitted
// as an importer loads them from the chain. Deps are the author's own and meet the rules of a new deploy.
// A refusal is reported as ErrRefused, any other error means the check itself could not run.
func Deploy(dir string, deps ...string) error { return DeployAt(defaultBlock, dir, deps, nil) }

// DeployAt is Deploy with the keeper's context at block. A zero field of block takes the default.
func DeployAt(block Block, dir string, deps, chainDeps []string) error {
	block.Height = cmp.Or(block.Height, defaultBlock.Height)

	if block.Time.IsZero() {
		block.Time = defaultBlock.Time
	}

	tc, err := loadToolchain()
	if err != nil {
		return err
	}

	mod, err := gnomod.ParseDir(dir)
	if err != nil {
		return fmt.Errorf("read gnomod.toml: %w", err)
	}

	c, err := newChainAt(tc, block)
	if err != nil {
		return err
	}

	deployed := map[string]bool{avlPath: true}

	err = c.deployDeps(tc.examplesDir, chainDeps, deployed, asOnChain)
	if err != nil {
		return err
	}

	err = c.deployDeps(tc.examplesDir, deps, deployed, asNew)
	if err != nil {
		return err
	}

	return c.deployTree(tc.examplesDir, mod.Module, dir, deployed, asNew)
}

// deployDeps deploys each dep directory in order. A refused dep is reported with its directory.
func (c *chain) deployDeps(
	examples string,
	deps []string,
	deployed map[string]bool,
	admit func(sdk.Context) sdk.Context,
) error {
	for _, dep := range deps {
		depMod, err := gnomod.ParseDir(dep)
		if err != nil {
			return fmt.Errorf("read gnomod.toml of dep %s: %w", dep, err)
		}

		err = c.deployTree(examples, depMod.Module, dep, deployed, admit)
		if errors.Is(err, ErrRefused) {
			reasonText := strings.TrimPrefix(err.Error(), ErrRefused.Error()+": ")

			return fmt.Errorf("%w: dep %s: %s", ErrRefused, dep, reasonText)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// ownerPath is a realm path whose first element is an address, which only that address may deploy.
var ownerPath = regexp.MustCompile(`^gno\.land/r/(g1[0-9a-z]+)(?:/|$)`)

// creatorOf is who deployed the package on the chain: the creator its gnomod.toml names, else the address in a
// gno.land/r/g1... path, else the harness's own caller. An address that does not parse is an error, not a refusal.
func (c *chain) creatorOf(path string, files []*std.MemFile) (crypto.Address, error) {
	named := ""

	for _, f := range files {
		if f.Name != modFile {
			continue
		}

		mod, err := gnomod.ParseBytes(f.Name, []byte(f.Body))
		if err == nil {
			named = mod.AddPkg.Creator
		}
	}

	if m := ownerPath.FindStringSubmatch(path); named == "" && m != nil {
		named = m[1]
	}

	if named == "" {
		return c.caller, nil
	}

	creator, err := crypto.AddressFromBech32(named)
	if err != nil {
		return crypto.Address{}, fmt.Errorf(
			"creator %q of %s is not an address: %w",
			named,
			path,
			err,
		)
	}

	return creator, nil
}

// reason is the refusal's most specific line. The keeper puts the detail, such as the type error, on a message trace.
func reason(err error) string {
	_, traces, ok := strings.Cut(fmt.Sprintf("%+v", err), "Msg Traces:\n")
	if ok {
		_, detail, found := strings.Cut(traces, " - ")
		if found {
			line, _, _ := strings.Cut(detail, "\n")

			return line[:min(len(line), maxErrorLine)]
		}
	}

	return firstLine(err)
}

func (c *chain) deployTree(
	examples, path, dir string,
	deployed map[string]bool,
	admit func(sdk.Context) sdk.Context,
) error {
	mpkg, err := gnolang.ReadMemPackage(dir, path, gnolang.MPUserProd)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	deployed[path] = true

	// An import the examples lack is left for the keeper to refuse.
	_, err = c.deployImports(examples, mpkg.Files, deployed)
	if err != nil {
		return err
	}

	creator, err := c.creatorOf(path, mpkg.Files)
	if err != nil {
		return err
	}

	err = c.deployAs(creator, path, mpkg.Files, admit)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrRefused, reason(err))
	}

	return nil
}

// deployImports deploys the gno.land packages the files import from the examples, and returns those the examples lack.
func (c *chain) deployImports(
	examples string,
	files []*std.MemFile,
	deployed map[string]bool,
) ([]string, error) {
	src, err := scanGno(files)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrRefused, firstLine(err))
	}

	var missing []string

	for _, imp := range src.imports {
		if deployed[imp] {
			continue
		}

		impDir := filepath.Join(examples, filepath.FromSlash(imp))

		_, err = os.Stat(impDir)
		if err != nil {
			missing = append(missing, imp)

			continue
		}

		err = c.deployTree(examples, imp, impDir, deployed, asOnChain)
		if err != nil {
			return nil, err
		}
	}

	return missing, nil
}

// gnoSource is what one parse of the realm's files gives: the gno.land packages they import and the plain functions
// they declare.
type gnoSource struct {
	imports  []string
	declared map[string]bool
}

// scanGno parses the .gno files once.
func scanGno(files []*std.MemFile) (*gnoSource, error) {
	src := &gnoSource{declared: map[string]bool{}}
	fset := token.NewFileSet()

	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".gno") {
			continue
		}

		parsed, err := parser.ParseFile(fset, f.Name, f.Body, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", f.Name, err)
		}

		for _, spec := range parsed.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			if strings.HasPrefix(imp, "gno.land/") {
				src.imports = append(src.imports, imp)
			}
		}

		for _, decl := range parsed.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				src.declared[fn.Name.Name] = true
			}
		}
	}

	return src, nil
}
