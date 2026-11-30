package apiserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ErrOffline is returned when --offline refuses to download kube-apiserver,
// etcd, and kubectl, and those binaries are not already on disk.
var ErrOffline = errors.New("offline and the API server binaries are not on disk")

// StartLocal starts kube-apiserver and etcd from binaries already on disk.
// It does not contact the network. binDir, when set, is used as that directory.
// Otherwise the newest cached patch of version is used.
func StartLocal(ctx context.Context, version, binDir string) (*Server, error) {
	dir, err := LocalBinaries(version, binDir)
	if err != nil {
		return nil, err
	}
	return start(ctx, version, dir, startOptions{})
}

// LocalBinaries is the directory that already holds kube-apiserver, etcd, and
// kubectl for version. version is a minor or a patch. An empty binDir searches
// the user cache. The newest patch wins when version is a minor.
func LocalBinaries(version, binDir string) (string, error) {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		return "", fmt.Errorf("%w: kubernetes version is empty", ErrOffline)
	}
	if binDir != "" {
		if binariesPresent(binDir) {
			return binDir, nil
		}
		return "", fmt.Errorf("%w: %s", ErrOffline, binDir)
	}
	root, err := CacheRoot()
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: %s", ErrOffline, version)
		}
		return "", err
	}
	suffix := "-" + runtime.GOOS + "-" + runtime.GOARCH
	best := ""
	bestPatch := -1
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, suffix) {
			continue
		}
		have := strings.TrimSuffix(name, suffix)
		if !versionMatches(version, have) {
			continue
		}
		dir := filepath.Join(root, name)
		if !binariesPresent(dir) {
			continue
		}
		patch := patchNumber(have)
		if patch < bestPatch {
			continue
		}
		bestPatch = patch
		best = dir
	}
	if best == "" {
		return "", fmt.Errorf("%w: %s", ErrOffline, version)
	}
	return best, nil
}

func versionMatches(want, have string) bool {
	if want == have {
		return true
	}
	if strings.Count(want, ".") >= 2 {
		return false
	}
	return strings.HasPrefix(have, want+".")
}

func patchNumber(version string) int {
	parts := strings.Split(version, ".")
	if len(parts) < 3 {
		return 0
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return -1
	}
	return n
}

func binariesPresent(dir string) bool {
	for _, name := range []string{"kube-apiserver", "etcd", "kubectl"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}
