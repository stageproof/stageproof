package config

import (
	"context"
	"strings"
	"time"

	"github.com/stageproof/stageproof/internal/verdict"
)

const (
	ruleConfigChanged = "config.changed_in_pr"
	ruleIgnoreExpired = "config.ignore_expired"
)

// CheckSettings is the config a command already chose.
// Changed is true when check-pr saw a different .stageproof.yaml on the branch.
type CheckSettings struct {
	Config  *Config
	Changed bool
}

type ctxKey struct{}

// WithCheck carries the config into stageproof check.
// check-pr sets it from the base ref so the working tree is not read.
func WithCheck(ctx context.Context, cfg *Config, changed bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, ctxKey{}, CheckSettings{Config: cfg, Changed: changed})
}

// FromContext reports the config a caller injected.
func FromContext(ctx context.Context) (CheckSettings, bool) {
	if ctx == nil {
		return CheckSettings{}, false
	}
	st, ok := ctx.Value(ctxKey{}).(CheckSettings)
	return st, ok
}

// Scope is the chart a check is looking at.
// An ignore with chart set matches Name or Path. Empty Name and Path
// match only ignores that do not name a chart.
type Scope struct {
	Name string
	Path string
}

// Apply rewrites severities from policy and marks ignore matches.
// An expired entry does not match. It adds config.ignore_expired instead.
// Findings stay in the report. Chart-scoped ignores do not match here.
func Apply(cfg *Config, rep *verdict.Report, now time.Time) {
	apply(cfg, rep, Scope{}, 0, now, true)
}

// ApplyScoped is Apply for one chart. Chart policy wins over the repository
// policy when both match the same rule at the same prefix length, and when
// the chart prefix is longer.
func ApplyScoped(cfg *Config, rep *verdict.Report, scope Scope, now time.Time) {
	apply(cfg, rep, scope, 0, now, true)
}

// ApplyNew marks findings added after Apply.
// It does not add config.ignore_expired again.
func ApplyNew(cfg *Config, rep *verdict.Report, from int, now time.Time) {
	apply(cfg, rep, Scope{}, from, now, false)
}

// ApplyNewScoped is ApplyNew for one chart.
func ApplyNewScoped(cfg *Config, rep *verdict.Report, scope Scope, from int, now time.Time) {
	apply(cfg, rep, scope, from, now, false)
}

func apply(cfg *Config, rep *verdict.Report, scope Scope, from int, now time.Time, expired bool) {
	if cfg == nil || rep == nil {
		return
	}
	if from < 0 {
		from = 0
	}
	if from > len(rep.Findings) {
		return
	}
	today := dateOnly(now.UTC())
	chartPolicy := cfg.policyFor(scope)
	for i := from; i < len(rep.Findings); i++ {
		f := &rep.Findings[i]
		f.Severity = cfg.level(f.RuleID, f.Severity, chartPolicy)
		if ign, ok := cfg.match(f.RuleID, f.Resource, scope, today); ok {
			f.Ignored = true
			f.IgnoreReason = strings.TrimSpace(ign.Reason)
			f.IgnoreExpires = strings.TrimSpace(ign.Expires)
		}
	}
	if !expired {
		return
	}
	for _, ign := range cfg.Ignores {
		exp, err := time.Parse("2006-01-02", strings.TrimSpace(ign.Expires))
		if err != nil || !today.After(exp) {
			continue
		}
		if !chartScopeMatch(ign.Chart, scope) {
			continue
		}
		rep.Findings = append(rep.Findings, cfg.expiredFinding(ign, chartPolicy))
	}
}

// NoteConfigChanged appends config.changed_in_pr when it is not already there.
// A blocker that is not ignored moves the result to BLOCKED.
func NoteConfigChanged(cfg *Config, rep *verdict.Report, now time.Time) {
	if rep == nil || rep.HasRule(ruleConfigChanged) {
		return
	}
	f := verdict.Finding{
		RuleID:   ruleConfigChanged,
		Severity: verdict.SeverityWarning,
		File:     ".stageproof.yaml",
		Message:  "This pull request changes .stageproof.yaml. check-pr reads that file from the base ref, so this change does not affect ignores, policy, or the other settings.",
	}
	if cfg != nil {
		f.Severity = cfg.level(f.RuleID, f.Severity, nil)
		if ign, ok := cfg.match(f.RuleID, "", Scope{}, dateOnly(now.UTC())); ok {
			f.Ignored = true
			f.IgnoreReason = strings.TrimSpace(ign.Reason)
			f.IgnoreExpires = strings.TrimSpace(ign.Expires)
		}
	}
	rep.Findings = append(rep.Findings, f)
	if f.Severity == verdict.SeverityBlocker && !f.Ignored {
		rep.Verdict = verdict.Blocked
		rep.ExitCode = verdict.Blocked.ExitCode()
	}
}

func (c *Config) expiredFinding(ign Ignore, chartPolicy map[string]string) verdict.Finding {
	resource := strings.TrimSpace(ign.Resource)
	if resource == "" {
		resource = "*"
	}
	f := verdict.Finding{
		RuleID:   ruleIgnoreExpired,
		Severity: verdict.SeverityWarning,
		Resource: resource,
		Message:  "Ignore of " + strings.TrimSpace(ign.Rule) + " for " + resource + " expired on " + strings.TrimSpace(ign.Expires) + ". Reason: " + oneLine(ign.Reason) + ". It no longer matches.",
	}
	f.Severity = c.level(f.RuleID, f.Severity, chartPolicy)
	return f
}

// policyFor returns the chart policy whose path or name matches scope.
// The first matching charts entry wins.
func (c *Config) policyFor(scope Scope) map[string]string {
	if c == nil {
		return nil
	}
	path := slash(scope.Path)
	name := strings.TrimSpace(scope.Name)
	for _, ch := range c.Charts {
		if path != "" && slash(ch.Path) == path {
			return ch.Policy
		}
		if name != "" && strings.TrimSpace(ch.Name) == name {
			return ch.Policy
		}
	}
	return nil
}

// level merges repository policy with chart policy.
// The longest matching prefix wins. At the same length, the chart entry wins.
func (c *Config) level(id string, fallback verdict.Severity, chartPolicy map[string]string) verdict.Severity {
	if c == nil && len(chartPolicy) == 0 {
		return fallback
	}
	bestLen := -1
	best := ""
	fromChart := false
	consider := func(key, level string, chart bool) {
		key = strings.TrimSpace(key)
		if key == "" {
			return
		}
		if key != id && !strings.HasPrefix(id, key+".") {
			return
		}
		if len(key) > bestLen || (len(key) == bestLen && chart && !fromChart) {
			bestLen = len(key)
			best = level
			fromChart = chart
		}
	}
	if c != nil {
		for key, level := range c.Policy {
			consider(key, level, false)
		}
	}
	for key, level := range chartPolicy {
		consider(key, level, true)
	}
	switch best {
	case "block":
		return verdict.SeverityBlocker
	case "warn":
		return verdict.SeverityWarning
	case "info":
		return verdict.SeverityInfo
	default:
		return fallback
	}
}

func (c *Config) match(ruleID, resource string, scope Scope, today time.Time) (Ignore, bool) {
	if c == nil {
		return Ignore{}, false
	}
	for _, ign := range c.Ignores {
		if strings.TrimSpace(ign.Rule) != ruleID {
			continue
		}
		exp, err := time.Parse("2006-01-02", strings.TrimSpace(ign.Expires))
		if err != nil || today.After(exp) {
			continue
		}
		if !resourceMatch(ign.Resource, resource) {
			continue
		}
		if !chartScopeMatch(ign.Chart, scope) {
			continue
		}
		return ign, true
	}
	return Ignore{}, false
}

func chartScopeMatch(pattern string, scope Scope) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	if scope.Name != "" && (pattern == scope.Name || globMatch(pattern, scope.Name)) {
		return true
	}
	path := slash(scope.Path)
	if path != "" && (pattern == path || globMatch(pattern, path)) {
		return true
	}
	return false
}

func slash(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return strings.TrimSuffix(strings.ReplaceAll(path, "\\", "/"), "/")
}

func resourceMatch(pattern, resource string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	return globMatch(pattern, resource)
}

// pathMatch matches a repo-relative path.
// A single * stays inside one path segment. ** crosses segments.
func pathMatch(pattern, value string) bool {
	pattern = slash(pattern)
	value = slash(value)
	if pattern == "" || value == "" {
		return false
	}
	return pathParts(strings.Split(pattern, "/"), strings.Split(value, "/"))
}

func pathParts(pat, val []string) bool {
	if len(pat) == 0 {
		return len(val) == 0
	}
	if pat[0] == "**" {
		if pathParts(pat[1:], val) {
			return true
		}
		if len(val) == 0 {
			return false
		}
		return pathParts(pat, val[1:])
	}
	if len(val) == 0 {
		return false
	}
	if segmentMatch(pat[0], val[0]) {
		return pathParts(pat[1:], val[1:])
	}
	return false
}

func segmentMatch(pattern, value string) bool {
	pi, si := 0, 0
	star, mark := -1, 0
	for si < len(value) {
		if pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == value[si]) {
			pi++
			si++
			continue
		}
		if pi < len(pattern) && pattern[pi] == '*' {
			star = pi
			mark = si
			pi++
			continue
		}
		if star >= 0 {
			pi = star + 1
			mark++
			si = mark
			continue
		}
		return false
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func globMatch(pattern, value string) bool {
	pi, si := 0, 0
	star, mark := -1, 0
	for si < len(value) {
		if pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == value[si]) {
			pi++
			si++
			continue
		}
		if pi < len(pattern) && pattern[pi] == '*' {
			star = pi
			mark = si
			pi++
			continue
		}
		if star >= 0 {
			pi = star + 1
			mark++
			si = mark
			continue
		}
		return false
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func dateOnly(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
