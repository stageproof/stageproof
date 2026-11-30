package apiserver

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocalBinariesUsesTheNewestCachedPatch(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	root := filepath.Join(cache, "stageproof", "envtest")
	older := filepath.Join(root, "1.35.1-"+runtime.GOOS+"-"+runtime.GOARCH)
	newer := filepath.Join(root, "1.35.12-"+runtime.GOOS+"-"+runtime.GOARCH)
	other := filepath.Join(root, "1.36.0-"+runtime.GOOS+"-"+runtime.GOARCH)
	for _, dir := range []string{older, newer, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"kube-apiserver", "etcd", "kubectl"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := LocalBinaries("1.35", "")
	if err != nil || got != newer {
		t.Fatalf("LocalBinaries = %s %v", got, err)
	}
	exact, err := LocalBinaries("v1.35.1", "")
	if err != nil || exact != older {
		t.Fatalf("exact = %s %v", exact, err)
	}
	if _, err := LocalBinaries("1.37", ""); err == nil {
		t.Fatal("a minor with no cache must fail")
	}
}
