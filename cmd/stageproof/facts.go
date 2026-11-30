package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/stageproof/stageproof/internal/facts"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const factsUsage = "usage: stageproof facts export [--kubeconfig <file>] [--context <name>] --out <file> [--helm-releases]"

func runFacts(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] != "export" {
		_, _ = fmt.Fprintln(os.Stderr, factsUsage)
		return 2
	}
	fs := flag.NewFlagSet("facts export", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	kubeconfig := fs.String("kubeconfig", "", "Kubeconfig file. The default is $KUBECONFIG, or ~/.kube/config, the same file kubectl uses.")
	contextName := fs.String("context", "", "Context name. The default is current-context in that kubeconfig.")
	out := fs.String("out", "", "Path of the facts JSON file")
	helmReleases := fs.Bool("helm-releases", false, "Also read Helm release Secrets. This needs deploy/facts-helm-releases-clusterrole.yaml. Only the chart name, version, appVersion, release, and namespace are kept.")
	if err := fs.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*out) == "" {
		_, _ = fmt.Fprintln(os.Stderr, factsUsage)
		return 2
	}
	cfg, err := factsRESTConfig(*kubeconfig, *contextName)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "facts export: %v\n", err)
		return 2
	}
	doc, err := facts.Export(ctx, cfg, facts.ExportOptions{HelmReleases: *helmReleases})
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "facts export: %v\n", err)
		return 2
	}
	if err := facts.Write(*out, doc); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "facts export: %v\n", err)
		return 2
	}
	_, _ = fmt.Fprintf(os.Stdout, "%s\n%s\n", doc.ServerVersion, *out)
	return 0
}

// factsRESTConfig uses the kubeconfig and context kubectl would use.
// An explicit file or context replaces that default. It does not dial the API.
func factsRESTConfig(kubeconfig, contextName string) (*rest.Config, error) {
	kubeconfig = strings.TrimSpace(kubeconfig)
	contextName = strings.TrimSpace(contextName)
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if kubeconfig != "" {
		rules.ExplicitPath = kubeconfig
	} else if !kubeconfigFileExists(rules) {
		return nil, fmt.Errorf("no kubeconfig found. Pass --kubeconfig, or set KUBECONFIG. kubectl uses %s", clientcmd.RecommendedHomeFile)
	}
	overrides := &clientcmd.ConfigOverrides{}
	if contextName != "" {
		overrides.CurrentContext = contextName
	}
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
	raw, err := cc.RawConfig()
	if err != nil {
		return nil, err
	}
	if contextName == "" && strings.TrimSpace(raw.CurrentContext) == "" {
		return nil, fmt.Errorf("kubeconfig has no current context. Pass --context")
	}
	return cc.ClientConfig()
}

func kubeconfigFileExists(rules *clientcmd.ClientConfigLoadingRules) bool {
	for _, path := range rules.GetLoadingPrecedence() {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func loadClusterFacts(path string) (*facts.Document, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}
	doc, err := facts.Load(path)
	if err != nil {
		return nil, fmt.Errorf("cluster facts: %w", err)
	}
	return doc, nil
}
