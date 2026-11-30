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

// clusterFactsLive is the --cluster-facts value that reads the cluster now.
// A bare --cluster-facts is rewritten to this before flag parsing. A path
// still names a file written by stageproof facts export.
const clusterFactsLive = "live"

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

// normalizeClusterFactsArgs lets --cluster-facts stand alone. The flag package
// otherwise requires a value, so a following flag would be eaten as a path.
func normalizeClusterFactsArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg != "--cluster-facts" {
			out = append(out, arg)
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			out = append(out, arg)
			continue
		}
		out = append(out, "--cluster-facts="+clusterFactsLive)
	}
	return out
}

// loadClusterFacts reads a facts file, or the cluster kubectl uses when spec is live.
// kubeconfig, contextName, and helmReleases apply only to that live read.
func clusterFactsFlagError(spec, kubeconfig, contextName string, helmReleases bool) string {
	spec = strings.TrimSpace(spec)
	if strings.TrimSpace(kubeconfig) == "" && strings.TrimSpace(contextName) == "" && !helmReleases {
		return ""
	}
	if spec == clusterFactsLive {
		return ""
	}
	if spec == "" {
		return "--kubeconfig, --context, and --helm-releases are used when --cluster-facts reads the cluster"
	}
	return "--kubeconfig, --context, and --helm-releases are used when --cluster-facts reads the cluster. A file already has the facts"
}

func loadClusterFacts(ctx context.Context, spec, kubeconfig, contextName string, helmReleases bool) (*facts.Document, error) {
	if msg := clusterFactsFlagError(spec, kubeconfig, contextName, helmReleases); msg != "" {
		return nil, fmt.Errorf("%s", msg)
	}
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	if spec == clusterFactsLive {
		return exportClusterFacts(ctx, kubeconfig, contextName, helmReleases)
	}
	doc, err := facts.Load(spec)
	if err != nil {
		return nil, fmt.Errorf("cluster facts: %w", err)
	}
	return doc, nil
}

func exportClusterFacts(ctx context.Context, kubeconfig, contextName string, helmReleases bool) (*facts.Document, error) {
	cfg, err := factsRESTConfig(kubeconfig, contextName)
	if err != nil {
		return nil, err
	}
	doc, err := facts.Export(ctx, cfg, facts.ExportOptions{HelmReleases: helmReleases})
	if err != nil {
		return nil, fmt.Errorf("cluster facts: %w", err)
	}
	return doc, nil
}
