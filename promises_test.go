package main

// The promises in the README, checked by reading the source.
//
// This gets pointed at the only other copy of somebody's photos. A change that
// taught it to write, or to phone anywhere, would compile and pass every other
// test here.

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sources(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, name := range names {
		if !strings.HasSuffix(name, "_test.go") {
			out = append(out, name)
		}
	}
	if len(out) < 6 {
		t.Fatalf("only found %d source files, so this is not looking at the program", len(out))
	}
	return out
}

// Naming what is allowed instead of what is not: a list of forbidden calls is
// always missing the next one.
func TestItOnlyImportsWhatItNeeds(t *testing.T) {
	allowed := map[string]bool{}
	for _, p := range strings.Fields(`archive/tar bufio bytes compress/gzip crypto/sha1 encoding/hex errors flag
		fmt io io/fs os path path/filepath regexp sort strings time unicode`) {
		allowed[p] = true
	}
	for _, name := range sources(t) {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); !allowed[p] {
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}

func TestItNeverWritesToDisk(t *testing.T) {
	allowed := map[string]bool{}
	for _, c := range strings.Fields(`os.Args os.Exit os.File os.ModeCharDevice os.Open os.Readlink os.Stat
		os.Stderr os.Stdin os.Stdout`) {
		allowed[c] = true
	}
	for _, name := range sources(t) {
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range strings.Split(string(body), "os.")[1:] {
			end := strings.IndexFunc(part, func(c rune) bool { return !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') })
			if end > 0 && part[0] >= 'A' && part[0] <= 'Z' && !allowed["os."+part[:end]] {
				t.Errorf("%s uses os.%s", name, part[:end])
			}
		}
	}
}

func TestNoDependencies(t *testing.T) {
	body, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "require") {
		t.Errorf("go.mod has a dependency in it:\n%s", body)
	}
}
