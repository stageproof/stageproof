package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	CurrentKubernetes    string            `yaml:"currentKubernetes,omitempty"`
	NextKubernetes       string            `yaml:"nextKubernetes,omitempty"`
	ServerSideApply      bool              `yaml:"serverSideApply,omitempty"`
	LiveTest             bool              `yaml:"liveTest"`
	RequireRehearsal     bool              `yaml:"requireRehearsal,omitempty"`
	Charts               []Chart           `yaml:"charts"`
	Applications         []Application     `yaml:"applications,omitempty"`
	TemplatePlaceholders map[string]string `yaml:"templatePlaceholders,omitempty"`
	CRDFiles             []string          `yaml:"crdFiles,omitempty"`
	Ignores              []Ignore          `yaml:"ignores,omitempty"`
	Policy               map[string]string `yaml:"policy,omitempty"`
	// Exclude is a list of path globs. check-pr skips a discovered target
	// whose path matches one of them. The list is read from the base ref.
	Exclude []string    `yaml:"exclude,omitempty"`
	Smoke   []SmokeTest `yaml:"smoke,omitempty"`

	// Legacy aliases accepted when loading older configs
	TargetKubernetes string   `yaml:"targetKubernetes,omitempty"`
	KubeVersion      string   `yaml:"kubeVersion,omitempty"`
	NextKubeVersion  string   `yaml:"nextKubeVersion,omitempty"`
	Rehearse         bool     `yaml:"rehearse,omitempty"`
	CRDBundles       []string `yaml:"crdBundles,omitempty"`
}

type Chart struct {
	Name        string   `yaml:"name"`
	Path        string   `yaml:"path"`
	ValuesFiles []string `yaml:"valuesFiles,omitempty"`
	// Policy overrides the repository policy for this chart.
	// A chart entry wins when its key is at least as long as the repository key.
	Policy map[string]string `yaml:"policy,omitempty"`
}

// Application is a Helm chart whose version and values live in other files,
// for example a Terraform variable and a values template.
type Application struct {
	Name        string    `yaml:"name"`
	RepoURL     string    `yaml:"repoURL"`
	Chart       string    `yaml:"chart"`
	VersionFrom FileMatch `yaml:"versionFrom"`
	ValuesFrom  []string  `yaml:"valuesFrom,omitempty"`
}

type FileMatch struct {
	File  string `yaml:"file"`
	Regex string `yaml:"regex"`
}

// SmokeTest is a command that runs in the temporary cluster after the upgrade
// and before the rollback. check-pr reads the list from the base ref.
type SmokeTest struct {
	Name    string `yaml:"name"`
	Run     string `yaml:"run"`
	Timeout string `yaml:"timeout,omitempty"`
}

// DefaultSmokeTimeout is used when a smoke test omits timeout.
const DefaultSmokeTimeout = 2 * time.Minute

// Duration returns the timeout for one smoke test. An empty timeout is two minutes.
func (s SmokeTest) Duration() (time.Duration, error) {
	raw := strings.TrimSpace(s.Timeout)
	if raw == "" {
		return DefaultSmokeTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("timeout must be greater than 0")
	}
	return d, nil
}

// Ignore keeps a finding in the report and stops it from blocking.
// Reason and expires are required. An expires date before today does not match.
type Ignore struct {
	Rule     string `yaml:"rule"`
	Resource string `yaml:"resource,omitempty"`
	// Chart limits the ignore to one chart name or repo-relative path.
	// Empty and * match every chart. The value is a glob.
	Chart   string `yaml:"chart,omitempty"`
	Reason  string `yaml:"reason"`
	Expires string `yaml:"expires"`
}

// FirstCapture returns the first parenthesized group of pattern in text.
func FirstCapture(text, pattern string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", err
	}
	m := re.FindStringSubmatch(text)
	if len(m) < 2 || m[1] == "" {
		return "", fmt.Errorf("pattern did not capture a value")
	}
	return m[1], nil
}

// CoversFile reports whether path is one of the files this application is read from.
func (a Application) CoversFile(path string) bool {
	path = filepath.ToSlash(path)
	if filepath.ToSlash(a.VersionFrom.File) == path {
		return true
	}
	for _, vf := range a.ValuesFrom {
		if filepath.ToSlash(vf) == path {
			return true
		}
	}
	return false
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadBytes(path, b)
}

// LoadBytes parses a config file that was already read, including a git blob.
func LoadBytes(path string, b []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.CurrentKubernetes == "" {
		switch {
		case cfg.KubeVersion != "":
			cfg.CurrentKubernetes = cfg.KubeVersion
		case cfg.TargetKubernetes != "":
			cfg.CurrentKubernetes = cfg.TargetKubernetes
		}
	}
	if cfg.NextKubernetes == "" && cfg.NextKubeVersion != "" {
		cfg.NextKubernetes = cfg.NextKubeVersion
	}
	if !cfg.LiveTest && cfg.Rehearse {
		cfg.LiveTest = true
	}
	if len(cfg.CRDFiles) == 0 && len(cfg.CRDBundles) > 0 {
		cfg.CRDFiles = cfg.CRDBundles
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	for i, ign := range c.Ignores {
		if strings.TrimSpace(ign.Rule) == "" {
			return fmt.Errorf("ignores[%d]: rule is required", i)
		}
		if strings.TrimSpace(ign.Reason) == "" {
			return fmt.Errorf("ignores[%d]: reason is required", i)
		}
		if _, err := time.Parse("2006-01-02", strings.TrimSpace(ign.Expires)); err != nil {
			return fmt.Errorf("ignores[%d]: expires must be a date YYYY-MM-DD", i)
		}
	}
	if err := validatePolicy("policy", c.Policy); err != nil {
		return err
	}
	for i, ch := range c.Charts {
		if err := validatePolicy(fmt.Sprintf("charts[%d].policy", i), ch.Policy); err != nil {
			return err
		}
	}
	for i, pattern := range c.Exclude {
		if strings.TrimSpace(pattern) == "" {
			return fmt.Errorf("exclude[%d]: pattern is empty", i)
		}
	}
	for i, sm := range c.Smoke {
		if strings.TrimSpace(sm.Name) == "" {
			return fmt.Errorf("smoke[%d]: name is required", i)
		}
		if strings.TrimSpace(sm.Run) == "" {
			return fmt.Errorf("smoke[%d]: run is required", i)
		}
		if _, err := sm.Duration(); err != nil {
			return fmt.Errorf("smoke[%d]: %w", i, err)
		}
	}
	return nil
}

func validatePolicy(where string, policy map[string]string) error {
	for rule, level := range policy {
		if strings.TrimSpace(rule) == "" {
			return fmt.Errorf("%s: a rule id is required", where)
		}
		switch level {
		case "block", "warn", "info":
		default:
			return fmt.Errorf("%s %s: level must be block, warn, or info", where, rule)
		}
	}
	return nil
}

// Excludes reports whether a discovered check-pr target matches an exclude glob.
// name is the chart or application name. path is the repo-relative path.
func (c *Config) Excludes(path, name string) bool {
	if c == nil {
		return false
	}
	path = filepath.ToSlash(strings.TrimSpace(path))
	name = strings.TrimSpace(name)
	for _, pattern := range c.Exclude {
		if pathMatch(pattern, path) || (name != "" && pathMatch(pattern, name)) {
			return true
		}
	}
	return false
}

// ValuesFilesFor returns the values files listed for the chart at chartPath.
// A listed file that is not on disk is an error. The chart is not checked
// against its default values.yaml instead. A chart that is not in the config,
// or a chart with no valuesFiles list, returns nil and no error so the caller
// can use values.yaml.
func (c *Config) ValuesFilesFor(chartPath string) ([]string, error) {
	if c == nil {
		return nil, nil
	}
	want := filepath.ToSlash(filepath.Clean(chartPath))
	for _, ch := range c.Charts {
		if filepath.ToSlash(filepath.Clean(ch.Path)) != want {
			continue
		}
		var found []string
		for _, vf := range ch.ValuesFiles {
			if _, err := os.Stat(vf); err != nil {
				if os.IsNotExist(err) {
					return nil, fmt.Errorf("values file %s for chart %s is missing", vf, ch.Path)
				}
				return nil, fmt.Errorf("values file %s for chart %s: %w", vf, ch.Path, err)
			}
			found = append(found, vf)
		}
		return found, nil
	}
	return nil, nil
}

// UndeclaredValuesError means check-pr found values files the settings do not
// list. The chart default is not used as a stand-in.
type UndeclaredValuesError struct {
	Chart string
	Files []string
}

func (e *UndeclaredValuesError) Error() string {
	return fmt.Sprintf("chart %s has values files that .stageproof.yaml does not list: %s. Add each values-*.yaml file and each file in ci/ to charts[].valuesFiles.", e.Chart, strings.Join(e.Files, ", "))
}

// HelmValues is the values files check-pr passes to one chart.
// values.yaml is the chart default. values-*.yaml and files in ci/ have to be
// listed in charts[].valuesFiles, or the chart is not checked. A list that
// names those files is what gets checked. The chart default is used only when
// no other values file exists.
func (c *Config) HelmValues(chartPath string) ([]string, error) {
	chart := filepath.ToSlash(filepath.Clean(chartPath))
	overlays := findValuesOverlays(chartPath, ".")
	extras := extraValueFiles(overlays)
	var listed []string
	declared := false
	if c != nil {
		for _, ch := range c.Charts {
			if filepath.ToSlash(filepath.Clean(ch.Path)) != chart {
				continue
			}
			if ch.ValuesFiles != nil {
				declared = true
				var err error
				listed, err = c.ValuesFilesFor(chartPath)
				if err != nil {
					return nil, err
				}
			}
			break
		}
	}
	if missing := missingValueFiles(extras, listed); len(missing) > 0 {
		return nil, &UndeclaredValuesError{Chart: chart, Files: missing}
	}
	if declared {
		return listed, nil
	}
	candidate := filepath.Join(chartPath, "values.yaml")
	if _, err := os.Stat(candidate); err == nil {
		return []string{filepath.ToSlash(candidate)}, nil
	}
	return nil, nil
}

func missingValueFiles(extras, listed []string) []string {
	have := map[string]bool{}
	for _, file := range listed {
		have[filepath.ToSlash(filepath.Clean(file))] = true
	}
	var missing []string
	for _, file := range extras {
		if !have[filepath.ToSlash(filepath.Clean(file))] {
			missing = append(missing, file)
		}
	}
	return missing
}

func extraValueFiles(overlays []string) []string {
	var extras []string
	for _, file := range overlays {
		if filepath.Base(file) == "values.yaml" && filepath.Base(filepath.Dir(file)) != "ci" {
			continue
		}
		extras = append(extras, file)
	}
	return extras
}

// Discover scans rootDir for Chart.yaml files and adjacent values*.yaml overlays.
func Discover(rootDir string) (*Config, error) {
	cfg := &Config{
		NextKubernetes:  "1.34",
		ServerSideApply: false,
		LiveTest:        false,
	}

	err := filepath.WalkDir(rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path == rootDir {
				return nil
			}
			switch d.Name() {
			case ".git", "node_modules", "moved":
				return filepath.SkipDir
			case "charts":
				// charts/ inside a chart holds its subcharts, which belong to the parent.
				// A charts/ directory anywhere else holds the charts themselves.
				if _, cErr := os.Stat(filepath.Join(filepath.Dir(path), "Chart.yaml")); cErr == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if d.Name() != "Chart.yaml" {
			return nil
		}

		chartDir := filepath.Dir(path)
		relDir, relErr := filepath.Rel(rootDir, chartDir)
		if relErr != nil {
			relDir = chartDir
		}

		var chartMeta struct {
			Name string `yaml:"name"`
			Type string `yaml:"type"`
		}
		if raw, rErr := os.ReadFile(path); rErr == nil {
			_ = yaml.Unmarshal(raw, &chartMeta)
		}
		if chartMeta.Type == "library" {
			return nil
		}
		if chartMeta.Name == "" {
			chartMeta.Name = filepath.Base(chartDir)
		}

		overlays := findValuesOverlays(chartDir, rootDir)
		cfg.Charts = append(cfg.Charts, Chart{
			Name:        chartMeta.Name,
			Path:        filepath.ToSlash(relDir),
			ValuesFiles: overlays,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(cfg.Charts, func(i, j int) bool {
		return cfg.Charts[i].Path < cfg.Charts[j].Path
	})
	return cfg, nil
}

func findValuesOverlays(chartDir, rootDir string) []string {
	var found []string
	entries, err := os.ReadDir(chartDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			if n == "values.yaml" || (len(n) > 11 && n[:7] == "values-" && filepath.Ext(n) == ".yaml") {
				rel, rErr := filepath.Rel(rootDir, filepath.Join(chartDir, n))
				if rErr == nil {
					found = append(found, filepath.ToSlash(rel))
				}
			}
		}
	}
	ciDir := filepath.Join(chartDir, "ci")
	if ciEntries, ciErr := os.ReadDir(ciDir); ciErr == nil {
		for _, e := range ciEntries {
			if !e.IsDir() && filepath.Ext(e.Name()) == ".yaml" {
				rel, rErr := filepath.Rel(rootDir, filepath.Join(ciDir, e.Name()))
				if rErr == nil {
					found = append(found, filepath.ToSlash(rel))
				}
			}
		}
	}
	sort.Strings(found)
	return found
}

func Write(path string, cfg *Config) error {
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	header := "# Written by `stageproof init`. Settings for `stageproof check` and `stageproof check-pr`.\n"
	return os.WriteFile(path, append([]byte(header), b...), 0o644)
}
