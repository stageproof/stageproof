// Package website checks the static product site in web/.
package website

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const chartIndexURL = "https://stageproof.github.io/index/"

var (
	pages = []string{"index.html", "docs.html", "architecture.html", "security.html", "roadmap.html"}

	// The index site (stageproof/index, internal/site/header.go) copies this
	// header and the footer links, and its CI compares them with the live
	// pages. Change both together.
	wantNav = []navLink{
		{"Overview", "index.html"},
		{"Docs", "docs.html"},
		{"Charts", chartIndexURL},
		{"Check values", chartIndexURL + "values/"},
		{"Security", "security.html"},
		{"Roadmap", "roadmap.html"},
	}

	navBlock    = regexp.MustCompile(`(?s)<nav class="nav-links"[^>]*>(.*?)</nav>`)
	footerBlock = regexp.MustCompile(`(?s)<footer class="footer">.*?</footer>`)
	homeCode    = regexp.MustCompile(`(?s)<pre id="code-[a-z]+">(.*?)</pre>`)
	anchor      = regexp.MustCompile(`(?s)<a\s([^>]*)>(.*?)</a>`)
	hrefAttr    = regexp.MustCompile(`href="([^"]*)"`)
	tags        = regexp.MustCompile(`<[^>]+>`)
)

type navLink struct{ label, href string }

func webDir() string { return filepath.Join("..", "..", "web") }

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(webDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEveryPageHasTheSameNav(t *testing.T) {
	for _, page := range pages {
		html := read(t, page)
		m := navBlock.FindStringSubmatch(html)
		if m == nil {
			t.Fatalf("%s: no nav-links block", page)
		}
		var got []navLink
		active := 0
		for _, a := range anchor.FindAllStringSubmatch(m[1], -1) {
			h := hrefAttr.FindStringSubmatch(a[1])
			if h == nil {
				t.Fatalf("%s: nav link without href: %s", page, a[0])
			}
			got = append(got, navLink{strings.TrimSpace(tags.ReplaceAllString(a[2], "")), h[1]})
			if strings.Contains(a[1], `class="active"`) {
				active++
				if h[1] != page {
					t.Errorf("%s: active link is %s", page, h[1])
				}
			}
		}
		if len(got) != len(wantNav) {
			t.Fatalf("%s: nav = %v, want %v", page, got, wantNav)
		}
		for i := range wantNav {
			if got[i] != wantNav[i] {
				t.Errorf("%s: nav[%d] = %v, want %v", page, i, got[i], wantNav[i])
			}
		}
		inNav := false
		for _, link := range wantNav {
			inNav = inNav || link.href == page
		}
		if want := map[bool]int{true: 1, false: 0}[inNav]; active != want {
			t.Errorf("%s: %d active nav links, want %d", page, active, want)
		}
		for _, want := range []string{`id="theme-toggle"`, `id="nav-toggle"`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s: missing %s", page, want)
			}
		}
	}
}

func TestEveryPageHasTheSameFooter(t *testing.T) {
	want := ""
	for _, page := range pages {
		footer := footerBlock.FindString(read(t, page))
		if footer == "" {
			t.Fatalf("%s: no footer", page)
		}
		if want == "" {
			want = footer
			continue
		}
		if footer != want {
			t.Errorf("%s: footer differs from %s", page, pages[0])
		}
	}
	for _, href := range []string{chartIndexURL, chartIndexURL + "values/", chartIndexURL + "api/", "architecture.html"} {
		if !strings.Contains(want, `href="`+href+`"`) {
			t.Errorf("footer does not link %s", href)
		}
	}
}

// The usage tabs explain a command above its box. The box holds only what
// a reader copies.
func TestHomeCodeBoxesHoldOnlyCode(t *testing.T) {
	blocks := homeCode.FindAllStringSubmatch(read(t, "index.html"), -1)
	if len(blocks) < 5 {
		t.Fatalf("found %d usage code blocks, want 5", len(blocks))
	}
	for _, b := range blocks {
		for _, line := range strings.Split(b[1], "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") || strings.Contains(line, " # ") {
				t.Errorf("usage code block has a prose comment: %q", line)
			}
		}
	}
}

func TestFontsAreSelfHosted(t *testing.T) {
	err := filepath.WalkDir(webDir(), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".woff2") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, host := range []string{"fonts.googleapis.com", "fonts.gstatic.com"} {
			if strings.Contains(string(b), host) {
				t.Errorf("%s references %s", path, host)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	css := read(t, filepath.Join("assets", "styles.css"))
	for _, font := range []string{"newsreader-latin", "newsreader-latin-italic", "ibm-plex-sans-latin", "ibm-plex-mono-latin-400", "ibm-plex-mono-latin-600"} {
		if !strings.Contains(css, `url("fonts/`+font+`.woff2")`) {
			t.Errorf("styles.css does not load %s", font)
		}
		info, err := os.Stat(filepath.Join(webDir(), "assets", "fonts", font+".woff2"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() < 10000 {
			t.Errorf("%s.woff2 is %d bytes", font, info.Size())
		}
	}
	if !strings.Contains(read(t, filepath.Join("assets", "fonts", "LICENSE.txt")), "SIL OPEN FONT LICENSE") {
		t.Error("fonts/LICENSE.txt does not carry the OFL")
	}
	for _, page := range pages {
		if !strings.Contains(read(t, page), `href="assets/fonts/newsreader-latin.woff2" as="font"`) {
			t.Errorf("%s does not preload Newsreader", page)
		}
	}
}

func TestReferenceComesBeforeGuides(t *testing.T) {
	html := read(t, "docs.html")
	ref := strings.Index(html, `data-group="Reference"`)
	guides := strings.Index(html, `data-group="Guides"`)
	if ref < 0 || guides < 0 || ref > guides {
		t.Fatalf("Reference at %d, Guides at %d", ref, guides)
	}
	results := readTopic(t, html, "results")
	for _, want := range []string{"--format text", "standard output", "Standard error", "schema_version"} {
		if !strings.Contains(results, want) {
			t.Errorf("results page does not mention %s", want)
		}
	}
	if strings.Contains(html, "exit code <code>3</code>") || strings.Contains(html, "exit code 3") {
		t.Fatal("docs still claim exit code 3")
	}
}

func TestInstallLeadsWithTheLinuxHomePath(t *testing.T) {
	page := readTopic(t, read(t, "docs.html"), "install")
	linux := strings.Index(page, "<h2>Linux</h2>")
	mac := strings.Index(page, "<h2>Homebrew (macOS and Linux)</h2>")
	if linux < 0 || mac < 0 || linux > mac {
		t.Fatalf("Linux at %d, Homebrew at %d", linux, mac)
	}
	script := read(t, "install.sh")
	if !strings.Contains(page, script) {
		t.Fatal("install page does not show install.sh")
	}
	for _, want := range []string{"~/.local/bin", "checksums.txt", "install.sh | sh"} {
		if !strings.Contains(page, want) {
			t.Errorf("install page missing %s", want)
		}
	}
	if !strings.Contains(read(t, filepath.Join("assets", "docs.js")), "docs-subnav") {
		t.Error("docs.js does not build a section menu")
	}
}

func TestOverviewExplainsOptionValues(t *testing.T) {
	overview := readTopic(t, read(t, "docs.html"), "overview")
	for _, want := range []string{
		"Options and what each value does",
		"never connects to your cluster",
		"<code>--api-server</code>", "<code>auto</code>", "<code>off</code>", "<code>require</code>",
		"<code>--values-proof</code>", "<code>full</code>",
		"<code>--current-k8s</code>", "<code>--next-k8s</code>", "<code>--offline</code>",
		"<code>--live</code>", "<code>--format</code>", "<code>--config</code>",
	} {
		if !strings.Contains(overview, want) {
			t.Errorf("overview does not mention %s", want)
		}
	}
}

func readTopic(t *testing.T, html, id string) string {
	t.Helper()
	needle := `data-topic="` + id + `"`
	i := strings.Index(html, needle)
	if i < 0 {
		t.Fatalf("no topic %s", id)
	}
	rest := html[i:]
	end := strings.Index(rest, "</template>")
	if end < 0 {
		t.Fatal("topic has no end")
	}
	return rest[:end]
}

func TestThemeKeyIsShared(t *testing.T) {
	// stageproof.github.io/index/ reads the same key from the same origin.
	if !strings.Contains(read(t, filepath.Join("assets", "app.js")), `"stageproof-theme"`) {
		t.Error("app.js does not use the stageproof-theme key")
	}
	for _, page := range pages {
		if !strings.Contains(read(t, page), `localStorage.getItem("stageproof-theme")`) {
			t.Errorf("%s does not paint the stored theme before load", page)
		}
	}
}
