package commentlint

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type baselineFile struct {
	Go map[string]int `json:"go"`
	TS map[string]int `json:"ts"`
}

func keepDirective(text string) bool {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{
		"go:", "+build", "nolint", "lint:", "line ", "export ", "extern ", "cgo ", "#cgo", "Code generated",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func readBaseline(t *testing.T, path string) baselineFile {
	t.Helper()
	var b baselineFile
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	if b.Go == nil {
		b.Go = map[string]int{}
	}
	if b.TS == nil {
		b.TS = map[string]int{}
	}
	return b
}

func writeBaseline(t *testing.T, path string, b baselineFile) {
	t.Helper()
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatalf("encode baseline: %v", err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		t.Fatalf("write baseline: %v", err)
	}
}

func scanGo(t *testing.T, backendRoot string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	err := filepath.Walk(backendRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", path, parseErr)
		}
		count := 0
		for _, group := range file.Comments {
			if keepDirective(group.Text()) {
				continue
			}
			count++
		}
		if count == 0 {
			return nil
		}
		rel, relErr := filepath.Rel(backendRoot, path)
		if relErr != nil {
			return relErr
		}
		counts[filepath.ToSlash(rel)] = count
		return nil
	})
	if err != nil {
		t.Fatalf("scan go files: %v", err)
	}
	return counts
}

func TestNoNewComments(t *testing.T) {
	root := repoRoot(t)
	baselinePath := filepath.Join(root, ".commentlint-baseline.json")
	baseline := readBaseline(t, baselinePath)
	actual := scanGo(t, filepath.Join(root, "backend"))

	var violations []string
	for file, count := range actual {
		if count > baseline.Go[file] {
			violations = append(violations, fmt.Sprintf("%s: %d comment block(s), baseline allows %d", file, count, baseline.Go[file]))
		}
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		for _, v := range violations {
			t.Log(v)
		}
		t.Fatalf("new Go comments are banned; record design rationale in docs/adr/ instead (%d file(s))", len(violations))
	}

	if os.Getenv("COMMENTLINT_UPDATE") == "1" {
		if os.Getenv("COMMENTLINT_FORCE") != "1" {
			for file, count := range actual {
				if count > baseline.Go[file] {
					t.Fatalf("refusing to raise baseline for %s", file)
				}
			}
		}
		baseline.Go = actual
		writeBaseline(t, baselinePath, baseline)
	}
}
