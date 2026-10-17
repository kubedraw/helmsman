package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type violation struct {
	File    string
	Line    int
	Message string
}

func checkSource(filename string, source []byte) ([]violation, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, filename, source, 0)
	if err != nil {
		return nil, err
	}
	aliases := map[string]string{}
	var problems []violation
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		aliases[name] = path
		switch path {
		case "log", "log/slog", "golang.org/x/exp/slog", "github.com/sirupsen/logrus", "github.com/rs/zerolog":
			problems = append(problems, violation{filename, set.Position(spec.Pos()).Line, "use go.uber.org/zap for application logs"})
		}
		if name == "." && (path == "os" || path == "syscall") {
			problems = append(problems, violation{filename, set.Position(spec.Pos()).Line, "dot-imported environment readers are not allowed"})
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		if path := aliases[pkg.Name]; (path == "os" || path == "syscall") && (selector.Sel.Name == "Getenv" || selector.Sel.Name == "LookupEnv" || selector.Sel.Name == "Environ") {
			problems = append(problems, violation{filename, set.Position(call.Pos()).Line, "read environment configuration through cleanenv"})
		}
		return true
	})
	return problems, nil
}

func checkRepository(root string) ([]violation, error) {
	var problems []violation
	for _, directory := range []string{"backend", "cli"} {
		err := filepath.WalkDir(filepath.Join(root, directory), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case "vendor", "tmp", ".git":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			found, err := checkSource(filepath.ToSlash(relative), source)
			if err != nil {
				return err
			}
			problems = append(problems, found...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return problems, nil
}

func run(arguments []string) int {
	if len(arguments) != 1 {
		fmt.Fprintln(os.Stderr, "usage: check-conventions REPOSITORY_ROOT")
		return 2
	}
	root, err := filepath.Abs(arguments[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	problems, err := checkRepository(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	for _, problem := range problems {
		fmt.Printf("%s:%d: %s\n", problem.File, problem.Line, problem.Message)
	}
	if len(problems) != 0 {
		return 1
	}
	fmt.Println("Go configuration and logging conventions passed")
	return 0
}

func main() { os.Exit(run(os.Args[1:])) }
