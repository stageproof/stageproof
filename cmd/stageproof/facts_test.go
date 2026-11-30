package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stageproof/stageproof/internal/report"
	"github.com/stageproof/stageproof/internal/verdict"
)

func TestFactsExportRequiresFlags(t *testing.T) {
	if code := runFacts(context.Background(), nil); code != 2 {
		t.Fatalf("exit %d", code)
	}
	if code := runFacts(context.Background(), []string{"export"}); code != 2 {
		t.Fatalf("exit %d", code)
	}
	// A kubeconfig and a context are not required. The output path is.
	if code := runFacts(context.Background(), []string{"export", "--kubeconfig", "missing", "--context", "dev"}); code != 2 {
		t.Fatalf("exit %d, want 2 without --out", code)
	}
}

func TestFactsExportUsesKubectlDefaults(t *testing.T) {
	dir := t.TempDir()
	def := filepath.Join(dir, "config")
	other := filepath.Join(dir, "other")
	writeKubeconfig(t, def, "admin", "https://admin.example:6443", "other", "https://other.example:6443")
	writeKubeconfig(t, other, "picked", "https://picked.example:6443", "", "")
	t.Setenv("KUBECONFIG", def)

	cfg, err := factsRESTConfig("", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "https://admin.example:6443" {
		t.Fatalf("current context host %s", cfg.Host)
	}

	cfg, err = factsRESTConfig("", "other")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "https://other.example:6443" {
		t.Fatalf("named context host %s", cfg.Host)
	}

	cfg, err = factsRESTConfig(other, "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "https://picked.example:6443" {
		t.Fatalf("explicit file host %s", cfg.Host)
	}

	if _, err := factsRESTConfig("", "missing"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing context: %v", err)
	}
}

func TestFactsExportReportsAMissingKubeconfig(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "none"))
	_, err := factsRESTConfig("", "")
	if err == nil || !strings.Contains(err.Error(), "no kubeconfig found") {
		t.Fatalf("got %v", err)
	}
}

func TestFactsExportReportsAMissingCurrentContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\nclusters: []\ncontexts: []\nusers: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	_, err := factsRESTConfig("", "")
	if err == nil || !strings.Contains(err.Error(), "no current context") {
		t.Fatalf("got %v", err)
	}
}

func writeKubeconfig(t *testing.T, path, current, currentServer, extra, extraServer string) {
	t.Helper()
	text := "apiVersion: v1\nkind: Config\ncurrent-context: " + current + "\ncontexts:\n- name: " + current + "\n  context:\n    cluster: " + current + "\n    user: u\n"
	clusters := "clusters:\n- name: " + current + "\n  cluster:\n    server: " + currentServer + "\n"
	if extra != "" {
		text += "- name: " + extra + "\n  context:\n    cluster: " + extra + "\n    user: u\n"
		clusters += "- name: " + extra + "\n  cluster:\n    server: " + extraServer + "\n"
	}
	text += clusters + "users:\n- name: u\n  user:\n    token: fake\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRequiresAKubernetesVersion(t *testing.T) {
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
	writeFile(t, "before.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n")
	writeFile(t, "after.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n")
	stderr, code := runCheckStderr(t, []string{"--before", "before.yaml", "--after", "after.yaml", "--api-server", "off"})
	if code != 2 || !strings.Contains(stderr, "no Kubernetes version") {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
}

func TestBareClusterFactsReadsTheCluster(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "none"))
	for _, args := range [][]string{
		{"--cluster-facts", "--api-server", "off"},
		{"--cluster-facts", "live", "--api-server", "off"},
	} {
		stderr, code := runCheckStderr(t, args)
		if code != 2 || !strings.Contains(stderr, "no kubeconfig found") {
			t.Fatalf("args %q exit %d\n%s", args, code, stderr)
		}
		if strings.Contains(stderr, "flag needs an argument") {
			t.Fatalf("bare --cluster-facts was parsed as a missing value\n%s", stderr)
		}
	}
}

func TestClusterFactsFileRejectsKubeconfigFlags(t *testing.T) {
	stderr, code := runCheckStderr(t, []string{"--cluster-facts", "facts.json", "--kubeconfig", "unused", "--api-server", "off"})
	if code != 2 || !strings.Contains(stderr, "file already has the facts") {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
}

func runCheckStderr(t *testing.T, args []string) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	code := runCheckCtx(context.Background(), args)
	_ = w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String(), code
}

func TestClusterFactsSetTheVersionWhenTheFlagIsUnset(t *testing.T) {
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	manifest := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n  namespace: default\ndata:\n  note: one\n"
	writeFile(t, "before.yaml", manifest)
	writeFile(t, "after.yaml", manifest)
	writeFile(t, ".stageproof.yaml", "currentKubernetes: \"1.99\"\n")
	writeFile(t, "facts.json", `{
  "schema_version": 1,
  "server_version": "1.31.4",
  "nodes": [{"name": "a", "architecture": "amd64", "operating_system": "linux"}]
}
`)

	code := runCheckCtx(context.Background(), []string{
		"--before", "before.yaml", "--after", "after.yaml",
		"--api-server", "off", "--cluster-facts", "facts.json",
		"--format", "json", "--out", "report.json",
	})
	rep := readReport(t, "report.json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if rep.TargetK8s != "1.31" {
		t.Fatalf("facts file should set the version, got %s", rep.TargetK8s)
	}

	code = runCheckCtx(context.Background(), []string{
		"--before", "before.yaml", "--after", "after.yaml",
		"--api-server", "off", "--cluster-facts", "facts.json",
		"--current-k8s", "1.32",
		"--format", "json", "--out", "flag.json",
	})
	flagged := readReport(t, "flag.json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if flagged.TargetK8s != "1.32" {
		t.Fatalf("flag should win, got %s", flagged.TargetK8s)
	}

	code = runCheckCtx(context.Background(), []string{
		"--before", "before.yaml", "--after", "after.yaml",
		"--api-server", "off",
		"--format", "json", "--out", "file.json",
	})
	fromFile := readReport(t, "file.json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if fromFile.TargetK8s != "1.99" {
		t.Fatalf("without the flag the file stands, got %s", fromFile.TargetK8s)
	}
}

func TestCheckPRPassesClusterFactsFromTheOperator(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil || exec.Command("git", "version").Run() != nil {
		t.Skip("helm or git is not installed")
	}
	repo := t.TempDir()
	factsPath := filepath.Join(t.TempDir(), "facts.json")
	if err := os.WriteFile(factsPath, []byte(`{"schema_version":1,"server_version":"1.31.4"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	chart(t, "charts/api", "api", "1.0.0", "config.logLevel")
	writeFile(t, ".stageproof.yaml", `currentKubernetes: "1.99"
charts:
  - name: api
    path: charts/api
`)
	git(t, "init", "-q", "-b", "main")
	git(t, "add", "-A")
	git(t, "commit", "-q", "-m", "baseline")
	git(t, "checkout", "-q", "-b", "change")
	chart(t, "charts/api", "api", "2.0.0", "config.logLevel")
	git(t, "add", "-A")
	git(t, "commit", "-q", "-m", "bump")

	code := runCheckPR([]string{
		"--current-git", "main", "--api-server", "off", "--offline",
		"--cluster-facts", factsPath, "--out", "report.json",
	})
	raw, err := os.ReadFile("report.json")
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, raw)
	}
	var combined report.Combined
	if err := json.Unmarshal(raw, &combined); err != nil {
		t.Fatal(err)
	}
	if len(combined.Reports) != 1 || combined.Reports[0].TargetK8s != "1.31" {
		t.Fatalf("cluster facts were not passed through: %s", raw)
	}
}

func readReport(t *testing.T, path string) verdict.Report {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rep verdict.Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, raw)
	}
	return rep
}
