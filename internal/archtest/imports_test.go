package archtest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForbiddenImports(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		wantHit []string
	}{
		{"clean", "package x\nimport \"fmt\"\n", nil},
		{"genai sdk", "package x\nimport _ \"google.golang.org/genai\"\n", []string{"google.golang.org/genai"}},
		{"anthropic sdk", "package x\nimport _ \"github.com/anthropics/anthropic-sdk-go\"\n", []string{"github.com/anthropics/anthropic-sdk-go"}},
		{"mcp sdk", "package x\nimport _ \"github.com/modelcontextprotocol/go-sdk/mcp\"\n", []string{"github.com/modelcontextprotocol/go-sdk/mcp"}},
		{"internal agent pkg", "package x\nimport _ \"payments-demo/internal/agent\"\n", []string{"payments-demo/internal/agent"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(tc.src), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := ForbiddenImports(dir)
			if err != nil {
				t.Fatalf("ForbiddenImports: %v", err)
			}
			if len(got) != len(tc.wantHit) {
				t.Fatalf("got %v, want %v", got, tc.wantHit)
			}
			for i, h := range got {
				if h.Path != tc.wantHit[i] {
					t.Errorf("hit %d = %q, want %q", i, h.Path, tc.wantHit[i])
				}
			}
		})
	}
}

// TestCoreHasNoAIImports enforces the invariant: no LLM or AI SDK imports
// under internal/payments or internal/ledger.
func TestCoreHasNoAIImports(t *testing.T) {
	for _, dir := range []string{"../payments", "../ledger"} {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		hits, err := ForbiddenImports(dir)
		if err != nil {
			t.Fatalf("scan %s: %v", dir, err)
		}
		for _, h := range hits {
			t.Errorf("%s imports forbidden package %q", h.File, h.Path)
		}
	}
}
