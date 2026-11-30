package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stageproof/stageproof/internal/verdict"
)

func TestOfflineDoesNotDownloadTheAPIServer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	body := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n"
	writeFile(t, "before.yaml", body)
	writeFile(t, "after.yaml", body)

	code := runCheck([]string{
		"--before", "before.yaml", "--after", "after.yaml",
		"--current-k8s", "1.35", "--offline",
		"--format", "json", "--out", "offline.json",
	})
	raw, err := os.ReadFile("offline.json")
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || !strings.Contains(string(raw), "api_server_offline") {
		t.Fatalf("exit %d\n%s", code, raw)
	}

	code = runCheck([]string{
		"--before", "before.yaml", "--after", "after.yaml",
		"--current-k8s", "1.35", "--offline", "--api-server", "off",
		"--format", "json", "--out", "table.json",
	})
	tableRaw, err := os.ReadFile("table.json")
	if err != nil {
		t.Fatal(err)
	}
	var rep verdict.Report
	if err := json.Unmarshal(tableRaw, &rep); err != nil {
		t.Fatal(err)
	}
	if code != 0 || rep.Verdict != verdict.Passed {
		t.Fatalf("built-in table exit %d %s\n%s", code, rep.Verdict, tableRaw)
	}
}
