package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnknownFormatExits2(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "clean", "base")
	head := filepath.Join("..", "..", "testdata", "clean", "head")
	errText, code := runCheckStderr(t, []string{
		"--current-chart", base, "--new-chart", head,
		"--current-k8s", "1.35", "--api-server", "off", "--format", "xml",
	})
	if code != 2 || !strings.Contains(errText, "--format must be text") {
		t.Fatalf("exit %d\n%s", code, errText)
	}
}

func TestMarkdownAliasStillPrints(t *testing.T) {
	base, err := filepath.Abs(filepath.Join("..", "..", "testdata", "clean", "base"))
	if err != nil {
		t.Fatal(err)
	}
	head, err := filepath.Abs(filepath.Join("..", "..", "testdata", "clean", "head"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	code := runCheck([]string{
		"--current-chart", base, "--new-chart", head,
		"--current-k8s", "1.35", "--api-server", "off", "--format", "md",
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestUnknownApplyModeExits2(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "clean", "base")
	head := filepath.Join("..", "..", "testdata", "clean", "head")
	errText, code := runCheckStderr(t, []string{
		"--current-chart", base, "--new-chart", head,
		"--current-k8s", "1.35", "--api-server", "off", "--apply-mode", "nope",
	})
	if code != 2 || !strings.Contains(errText, "--apply-mode must be client or ssa") {
		t.Fatalf("exit %d\n%s", code, errText)
	}
}
