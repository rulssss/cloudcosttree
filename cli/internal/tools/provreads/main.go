// provreads lists, per Terraform resource type, the AWS SDK operations the
// terraform-provider-aws source can reach from that resource's Read path
// and from its Create/Update/Delete paths, following calls between
// functions of the same service package.
//
// Usage: provreads <service-package-dir> <aws_type>...
// Output (JSON): {"aws_type": {"read": [...ops], "create": [...], "update": [...], "delete": [...], "tags": bool}}
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type fn struct {
	ops   map[string]bool // conn.Op( calls
	calls map[string]bool // other identifiers called: pkg funcs or "Recv.Method"
}

var pagerWaiter = regexp.MustCompile(`^New([A-Z][A-Za-z0-9]+?)(Paginator|Waiter)$`)

var annot = regexp.MustCompile(`@(SDKResource|FrameworkResource)\("([a-z0-9_]+)"`)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: provreads <dir> <aws_type>...")
		os.Exit(2)
	}
	dir := os.Args[1]
	fset := token.NewFileSet()
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))

	funcs := map[string]*fn{}
	// type name -> (sdk func name | framework receiver type), from annotations
	sdkEntry := map[string]string{}
	fwEntry := map[string]string{}
	tagged := map[string]bool{}
	parsed := map[string]*ast.File{}

	for _, path := range files {
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			continue
		}
		parsed[path] = f
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			name := fd.Name.Name
			recv := ""
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				recv = typeName(fd.Recv.List[0].Type)
				name = recv + "." + name
			}
			info := &fn{ops: map[string]bool{}, calls: map[string]bool{}}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := ce.Fun.(type) {
				case *ast.Ident:
					info.calls[fun.Name] = true
				case *ast.SelectorExpr:
					// svc.NewXxxPaginator(conn, ...) / svc.NewXxxWaiter(conn, ...)
					if m := pagerWaiter.FindStringSubmatch(fun.Sel.Name); m != nil && len(ce.Args) > 0 {
						if a, ok := ce.Args[0].(*ast.Ident); ok && (strings.Contains(strings.ToLower(a.Name), "conn") || a.Name == "client") {
							info.ops[m[1]] = true
							return true
						}
					}
					if x, ok := fun.X.(*ast.Ident); ok {
						if strings.Contains(strings.ToLower(x.Name), "conn") || x.Name == "client" {
							info.ops[fun.Sel.Name] = true
						} else if recv != "" {
							// r.method(...) on the same receiver
							info.calls[recv+"."+fun.Sel.Name] = true
						}
					}
				}
				return true
			})
			// Function values passed by name (ReadWithoutTimeout: resourceXRead).
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if kv, ok := n.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Value.(*ast.Ident); ok {
						info.calls[id.Name] = true
					}
				}
				return true
			})
			funcs[name] = info

			if fd.Doc != nil {
				for _, c := range fd.Doc.List {
					if m := annot.FindStringSubmatch(c.Text); m != nil {
						if m[1] == "SDKResource" {
							sdkEntry[m[2]] = fd.Name.Name
						} else {
							// framework constructor returns &resourceX{}: find the struct type
							fwEntry[m[2]] = "?" + strings.Join(literalTypes(fd), ",")
						}
					}
					if strings.Contains(c.Text, "@Tags(") {
						for _, l := range fd.Doc.List {
							if m := annot.FindStringSubmatch(l.Text); m != nil {
								tagged[m[2]] = true
							}
						}
					}
				}
			}
		}
	}

	reach := func(starts []string) []string {
		seen := map[string]bool{}
		ops := map[string]bool{}
		var walk func(string)
		walk = func(n string) {
			if seen[n] {
				return
			}
			seen[n] = true
			f := funcs[n]
			if f == nil {
				return
			}
			for o := range f.ops {
				ops[o] = true
			}
			for c := range f.calls {
				walk(c)
			}
		}
		for _, s := range starts {
			walk(s)
		}
		out := make([]string, 0, len(ops))
		for o := range ops {
			out = append(out, o)
		}
		sort.Strings(out)
		return out
	}

	result := map[string]map[string]any{}
	for _, t := range os.Args[2:] {
		r := map[string]any{"tags": tagged[t]}
		if e, ok := sdkEntry[t]; ok {
			crud := sdkCRUD(funcs, e)
			for k, v := range crud {
				r[k] = reach([]string{v})
			}
			r["entry"] = e
		} else if cands, ok := fwEntry[t]; ok {
			typ := ""
			for _, c := range strings.Split(strings.TrimPrefix(cands, "?"), ",") {
				if _, has := funcs[c+".Read"]; has {
					typ = c
					break
				}
			}
			if typ == "" {
				r["error"] = "framework resource type with a Read method not found among " + cands
				result[t] = r
				continue
			}
			for _, k := range []string{"Create", "Read", "Update", "Delete"} {
				r[strings.ToLower(k)] = reach([]string{typ + "." + k})
			}
			r["entry"] = typ
		} else {
			r["error"] = "no @SDKResource/@FrameworkResource annotation found"
		}
		if tagged[t] {
			r["tags_read"] = reach([]string{"listTags"})
			r["tags_update"] = reach([]string{"updateTags"})
		}
		result[t] = r
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(result)
}

// sdkCRUD reads the schema.Resource literal returned by the entry function
// and returns the function wired to each CRUD field.
func sdkCRUD(funcs map[string]*fn, entry string) map[string]string {
	// funcs only records calls; re-derive from the call set by name suffix.
	out := map[string]string{}
	f := funcs[entry]
	if f == nil {
		return out
	}
	for c := range f.calls {
		lc := strings.ToLower(c)
		for _, op := range []string{"create", "read", "update", "delete"} {
			if strings.HasSuffix(lc, op) && strings.HasPrefix(lc, "resource") {
				out[op] = c
			}
		}
	}
	return out
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return typeName(t.X)
	}
	return ""
}

// literalTypes lists the composite-literal types a constructor builds; the
// framework resource type is the one that has a Read method (resolved in
// main once every file is parsed).
func literalTypes(fd *ast.FuncDecl) []string {
	var out []string
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if cl, ok := n.(*ast.CompositeLit); ok {
			if id := typeName(cl.Type); id != "" {
				out = append(out, id)
			}
		}
		return true
	})
	return out
}
