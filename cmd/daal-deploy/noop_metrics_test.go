package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The helper is built against a no-op prometheus client
// (third_party/prometheus-noop, the replace in go.mod), which is only
// right while nothing turns hcloud-go's instrumentation on. If anything
// in the publisher ever calls WithInstrumentation, its metrics would go
// nowhere without a word: this test fails first. Remove the replace (and
// accept the 0.7 MB) before turning metrics on.
func TestNothingTurnsOnHcloudInstrumentation(t *testing.T) {
	root := filepath.Join("..", "..", "publisher")
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("publisher sources not found at %s: %v", root, err)
	}
	seen := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		seen++
		if strings.Contains(string(b), "WithInstrumentation") {
			t.Errorf("%s names WithInstrumentation; the helper's prometheus is a no-op (third_party/prometheus-noop)", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 50 {
		t.Fatalf("only %d Go files under %s: the scan is not looking at the publisher", seen, root)
	}
}
