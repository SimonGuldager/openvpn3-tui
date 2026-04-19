package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}

	if got := CompactPath(filepath.Join(home, "Downloads")); !strings.HasPrefix(got, "~") {
		t.Errorf("CompactPath(home+Downloads) = %q; want ~/...", got)
	}
	if got := CompactPath("/etc/hosts"); got != "/etc/hosts" {
		t.Errorf("CompactPath(/etc/hosts) = %q; want unchanged", got)
	}
}

func TestPathCompleterDirectoryEntries(t *testing.T) {
	dir := t.TempDir()

	files := []string{"alpha.ovpn", "Beta.ovpn", "ignore.txt"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}

	c := NewPathCompleter()
	c.Update(dir + "/")

	got := c.Suggestions()
	if len(got) == 0 {
		t.Fatal("no suggestions")
	}

	// Directories first, then .ovpn files only; .txt excluded.
	foundOvpn := map[string]bool{}
	sawTxt := false
	dirsFirst := true
	sawFile := false
	for _, s := range got {
		if strings.HasSuffix(s, ".txt") {
			sawTxt = true
		}
		if strings.HasSuffix(s, ".ovpn") {
			foundOvpn[filepath.Base(s)] = true
			sawFile = true
		} else if strings.HasSuffix(s, "/") {
			if sawFile {
				dirsFirst = false
			}
		}
	}
	if sawTxt {
		t.Errorf("unexpected .txt file in suggestions: %v", got)
	}
	if !dirsFirst {
		t.Errorf("directories should come before files: %v", got)
	}
	if !foundOvpn["alpha.ovpn"] || !foundOvpn["Beta.ovpn"] {
		t.Errorf("missing .ovpn files: %v", got)
	}
}

func TestPathCompleterPrefixFilter(t *testing.T) {
	dir := t.TempDir()

	for _, f := range []string{"alpha.ovpn", "apple.ovpn", "beta.ovpn"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}

	c := NewPathCompleter()
	c.Update(filepath.Join(dir, "a"))

	got := c.Suggestions()
	for _, s := range got {
		base := filepath.Base(s)
		if !strings.HasPrefix(strings.ToLower(base), "a") {
			t.Errorf("non-prefix match in results: %q", s)
		}
	}
	if len(got) != 2 {
		t.Errorf("got %d matches for prefix 'a'; want 2", len(got))
	}
}

func TestPathCompleterSelectNextWrap(t *testing.T) {
	c := NewPathCompleter()
	c.suggestions = []string{"a", "b", "c"}
	c.selectedIndex = -1

	c.SelectNext()
	if c.selectedIndex != 0 {
		t.Errorf("after first Next, selectedIndex = %d; want 0", c.selectedIndex)
	}
	c.SelectNext()
	c.SelectNext()
	if c.selectedIndex != 2 {
		t.Errorf("selectedIndex = %d; want 2", c.selectedIndex)
	}
	c.SelectNext()
	if c.selectedIndex != 0 {
		t.Errorf("selectedIndex after wrap = %d; want 0", c.selectedIndex)
	}
}
