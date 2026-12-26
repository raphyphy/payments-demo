// Package archtest enforces architecture invariants from AGENTS.md.
package archtest

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// forbiddenPrefixes are import path prefixes that the deterministic core
// (internal/payments, internal/ledger) must never use.
var forbiddenPrefixes = []string{
	"google.golang.org/genai",
	"github.com/google/generative-ai-go",
	"github.com/anthropics/",
	"github.com/openai/",
	"github.com/sashabaranov/go-openai",
	"github.com/modelcontextprotocol/",
	"cloud.google.com/go/vertexai",
	"cloud.google.com/go/aiplatform",
	"payments-demo/internal/agent",
	"payments-demo/internal/mcp",
	"payments-demo/internal/llm",
}

// Hit is one forbidden import.
type Hit struct {
	File string
	Path string
}

// ForbiddenImports scans all .go files under root (tests included) and
// returns imports that match a forbidden prefix.
func ForbiddenImports(root string) ([]Hit, error) {
	var hits []Hit
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote import in %s: %w", path, err)
			}
			for _, pre := range forbiddenPrefixes {
				if strings.HasPrefix(p, pre) {
					hits = append(hits, Hit{File: path, Path: p})
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].File+hits[i].Path < hits[j].File+hits[j].Path })
	return hits, nil
}
