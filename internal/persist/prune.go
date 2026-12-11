package persist

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strings"
)

// pruneName stands in for the package name while a source is parsed, since the token is not an identifier.
const pruneName = "zzpkg"

var (
	rootFunc    = regexp.MustCompile(`^([oO]p\d+|runOp|Batch)$`)
	blankLines  = regexp.MustCompile(`\n\s*\n`)
	versionPath = regexp.MustCompile(`^v\d+$`)
)

// pruner removes the declarations of a realm source that its operations never reach.
type pruner struct {
	decls    map[string][]ast.Node // package-level name to the specs and functions that declare it
	methods  map[string][]*ast.FuncDecl
	imports  map[string]string // local name to import path
	blockers map[string]bool   // package-level variables and imports of other realms and packages
	keep     map[string]bool
}

// pruneSource returns src without the globals, types, helpers, imports and Dump lines that the operations do not
// reach, so the realm that is left is as small as the case allows.
func pruneSource(src string) (string, error) {
	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return "", err //nolint:wrapcheck // the parser's message says it all
	}

	p := newPruner(file)
	dump := p.markRoots(file)
	p.pruneDump(dump)
	p.dropDeclarations(file)

	var out bytes.Buffer

	err = format.Node(&out, fset, file)
	if err != nil {
		return "", fmt.Errorf("print pruned realm: %w", err)
	}

	formatted, err := format.Source(blankLines.ReplaceAll(out.Bytes(), []byte("\n")))
	if err != nil {
		return "", fmt.Errorf("format pruned realm: %w", err)
	}

	return string(formatted), nil
}

func newPruner(file *ast.File) *pruner {
	p := &pruner{
		decls:    map[string][]ast.Node{},
		methods:  map[string][]*ast.FuncDecl{},
		imports:  map[string]string{},
		blockers: map[string]bool{},
		keep:     map[string]bool{},
	}

	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			p.addFunc(d)
		case *ast.GenDecl:
			p.addGen(d)
		default:
		}
	}

	return p
}

func (p *pruner) addFunc(d *ast.FuncDecl) {
	if d.Recv == nil {
		p.decls[d.Name.Name] = append(p.decls[d.Name.Name], d)

		return
	}

	recv := receiverName(d.Recv.List[0].Type)
	p.methods[recv] = append(p.methods[recv], d)
}

func receiverName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return receiverName(e.X)
	case *ast.Ident:
		return e.Name
	}

	return ""
}

func (p *pruner) addGen(d *ast.GenDecl) {
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.ImportSpec:
			name := importName(s)
			p.imports[name] = strings.Trim(s.Path.Value, "\"")
			host, _, _ := strings.Cut(p.imports[name], "/")
			p.blockers[name] = strings.Contains(host, ".")
		case *ast.ValueSpec:
			for _, n := range s.Names {
				p.decls[n.Name] = append(p.decls[n.Name], s)
				p.blockers[n.Name] = d.Tok == token.VAR
			}
		case *ast.TypeSpec:
			p.decls[s.Name.Name] = append(p.decls[s.Name.Name], s)
		default:
		}
	}
}

func importName(s *ast.ImportSpec) string {
	if s.Name != nil {
		return s.Name.Name
	}

	parts := strings.Split(strings.Trim(s.Path.Value, "\""), "/")
	if last := parts[len(parts)-1]; !versionPath.MatchString(last) || len(parts) == 1 {
		return last
	}

	return parts[len(parts)-2]
}

func (p *pruner) known(name string) bool {
	_, isImport := p.imports[name]

	return isImport || len(p.decls[name]) > 0
}

// refs adds to into every package-level name or import that n mentions.
func (p *pruner) refs(n ast.Node, into map[string]bool) {
	if n == nil {
		return
	}

	ast.Inspect(n, func(n ast.Node) bool { return p.visit(n, into) })
}

// visit adds the names that n itself mentions, and says whether Inspect should go on into its children.
// Field names, selectors and the keys of composite literals are not references.
func (p *pruner) visit(n ast.Node, into map[string]bool) bool {
	if p.declRefs(n, into) {
		return false
	}

	switch x := n.(type) {
	case *ast.SelectorExpr:
		p.refs(x.X, into)

		return false
	case *ast.KeyValueExpr:
		if _, isName := x.Key.(*ast.Ident); isName {
			p.refs(x.Value, into)

			return false
		}
	case *ast.Ident:
		if p.known(x.Name) {
			into[x.Name] = true
		}
	default:
	}

	return true
}

// declRefs adds the names that a field or a declaration mentions, leaving out the names it declares.
func (p *pruner) declRefs(n ast.Node, into map[string]bool) bool {
	switch x := n.(type) {
	case *ast.Field:
		p.refs(x.Type, into)
	case *ast.ValueSpec:
		p.refs(x.Type, into)

		for _, v := range x.Values {
			p.refs(v, into)
		}
	case *ast.TypeSpec:
		p.refs(x.Type, into)
	default:
		return false
	}

	return true
}

// markNode keeps everything that n mentions.
func (p *pruner) markNode(n ast.Node) {
	if n == nil {
		return
	}

	if fn, ok := n.(*ast.FuncDecl); ok {
		n = &ast.FuncDecl{Recv: fn.Recv, Type: fn.Type, Body: fn.Body, Name: ast.NewIdent("_")}
	}

	into := map[string]bool{}
	p.refs(n, into)

	for name := range into {
		p.mark(name)
	}
}

func (p *pruner) mark(name string) {
	if p.keep[name] {
		return
	}

	p.keep[name] = true

	for _, d := range p.decls[name] {
		p.markNode(d)
	}

	for _, m := range p.methods[name] {
		p.markNode(m)
	}
}

// markRoots keeps what the operations reach and returns the Dump function, which is pruned apart.
func (p *pruner) markRoots(file *ast.File) *ast.FuncDecl {
	var dump *ast.FuncDecl

	p.keep["Dump"] = true
	p.keep["DumpC"] = true

	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}

		switch {
		case fn.Name.Name == "Dump":
			dump = fn
		case fn.Name.Name == "DumpC" || rootFunc.MatchString(fn.Name.Name):
			p.keep[fn.Name.Name] = false
			p.mark(fn.Name.Name)
		default:
		}
	}

	return dump
}

// blocked says whether n mentions a variable or import that is not kept.
func (p *pruner) blocked(n ast.Node) bool {
	into := map[string]bool{}
	p.refs(n, into)

	for name := range into {
		if p.blockers[name] && !p.keep[name] {
			return true
		}
	}

	return false
}

// pruneDump drops the statements of Dump that read what the operations never touch.
func (p *pruner) pruneDump(dump *ast.FuncDecl) {
	if dump == nil {
		return
	}

	for _, s := range dump.Body.List {
		if _, isReturn := s.(*ast.ReturnStmt); isReturn {
			p.markNode(s)
		}
	}

	dump.Body.List = p.filter(dump.Body.List)

	for _, s := range dump.Body.List {
		p.markNode(s)
	}
}

// accumulators are the locals of Dump that every statement may add to, so no statement taints them.
var accumulators = []string{"out", "id"}

// filter keeps the statements that read only kept state. A loop or condition stays only while its body does,
// and a local variable that a dropped statement declared or filled takes every statement that uses it along.
func (p *pruner) filter(list []ast.Stmt) []ast.Stmt {
	var kept, dropped []ast.Stmt

	for _, s := range list {
		if p.keeps(s) {
			kept = append(kept, s)
		} else {
			dropped = append(dropped, s)
		}
	}

	for {
		name := taintedLocal(list, kept, dropped)
		if name == "" {
			return kept
		}

		for _, s := range kept {
			if mentions(s, name) {
				dropped = append(dropped, s)
			}
		}

		kept = slices.DeleteFunc(kept, func(s ast.Stmt) bool { return mentions(s, name) })
	}
}

// keeps says whether s reads only kept state, after cutting what it has to lose from its body.
func (p *pruner) keeps(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.IfStmt:
		if s.Else != nil {
			return !p.blocked(s)
		}

		if p.blocked(s.Cond) || (s.Init != nil && p.blocked(s.Init)) {
			return false
		}

		s.Body.List = p.filter(s.Body.List)

		return len(s.Body.List) > 0
	case *ast.RangeStmt:
		if p.blocked(s.X) {
			return false
		}

		s.Body.List = p.filter(s.Body.List)

		return len(s.Body.List) > 0
	}

	return !p.blocked(s)
}

// taintedLocal is a local declared in list that a dropped statement mentions and a kept one still does.
func taintedLocal(list, kept, dropped []ast.Stmt) string {
	for _, s := range list {
		assign, ok := s.(*ast.AssignStmt)
		if !ok || assign.Tok != token.DEFINE {
			continue
		}

		for _, lhs := range assign.Lhs {
			name := lhs.(*ast.Ident).Name //nolint:forcetypeassert // the left of := is always names
			if name == "_" || slices.Contains(accumulators, name) {
				continue
			}

			if slices.ContainsFunc(dropped, func(s ast.Stmt) bool { return mentions(s, name) }) &&
				slices.ContainsFunc(kept, func(s ast.Stmt) bool { return mentions(s, name) }) {
				return name
			}
		}
	}

	return ""
}

func mentions(n ast.Node, name string) bool {
	found := false

	ast.Inspect(n, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}

		return !found
	})

	return found
}

// dropDeclarations removes every declaration that nothing kept mentions, then the imports nothing uses.
func (p *pruner) dropDeclarations(file *ast.File) {
	decls := make([]ast.Decl, 0, len(file.Decls))

	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil {
				name = receiverName(d.Recv.List[0].Type)
			}

			if !p.keep[name] {
				continue
			}
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}

			d.Specs = slices.DeleteFunc(d.Specs, func(s ast.Spec) bool { return !p.specKept(s) })
			if len(d.Specs) == 0 {
				continue
			}
		default:
		}

		decls = append(decls, d)
	}

	file.Decls = p.withUsedImports(file, decls)
}

// withUsedImports puts the imports that decls use in front of them.
func (p *pruner) withUsedImports(file *ast.File, decls []ast.Decl) []ast.Decl {
	used := map[string]bool{}

	for _, d := range decls {
		p.refs(d, used)
	}

	for _, d := range file.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT {
			continue
		}

		gen.Specs = slices.DeleteFunc(gen.Specs, func(s ast.Spec) bool {
			return !used[importName(s.(*ast.ImportSpec))] //nolint:forcetypeassert // an import declaration holds import specs
		})
		if len(gen.Specs) > 0 {
			decls = slices.Insert(decls, 0, ast.Decl(gen))
		}
	}

	return decls
}

func (p *pruner) specKept(s ast.Spec) bool {
	switch s := s.(type) {
	case *ast.ValueSpec:
		return slices.ContainsFunc(s.Names, func(n *ast.Ident) bool { return p.keep[n.Name] })
	case *ast.TypeSpec:
		return p.keep[s.Name.Name]
	}

	return true
}
