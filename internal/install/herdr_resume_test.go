package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHerdrReports(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux recovery")
	}
	home, _ := agentsHome(t, "agy", "agent", "opencode", "amp", "copilot", "pi", "hc")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	write(t, filepath.Join(home, ".gemini/config/hooks.json"), `{"personal":{"SessionStart":[{"command":"mine"}]}}`)
	write(t, filepath.Join(home, ".cursor/hooks.json"), `{"version":1,"hooks":{"sessionStart":[{"command":"mine"}]}}`)
	takt := fakeTakt(t, home)
	if _, ok := checkHerdrReports(home); ok {
		t.Fatal("missing reports passed")
	}
	for _, tc := range []struct {
		exe string
		n   int
	}{{"/opt/one/takt", 5}, {"/opt/one/takt", 0}, {"/opt/a b/takt", 5}, {takt, 5}, {"", 5}, {"", 0}} {
		got, notes := HerdrReports(home, tc.exe)
		if len(notes) != 0 || len(got) != tc.n {
			t.Fatalf("%q: %v %v", tc.exe, got, notes)
		}
		if lines, ok := checkHerdrReports(home); len(lines) != 5 || ok != (tc.exe == takt) {
			t.Fatalf("reports for %s: %v", tc.exe, lines)
		}
		for _, f := range resumeFiles(home) {
			data, _ := os.ReadFile(f.path)
			if (tc.exe != "") != strings.Contains(string(data), "herdr-resume") {
				t.Fatalf("incorrect hook in %s", f.path)
			}
			if (f.provider == "cursor" || f.provider == "agy") && !strings.Contains(string(data), "mine") {
				t.Fatalf("lost user hook in %s", f.path)
			}
		}
	}
}

func TestHerdrReportsRespectPersonalFiles(t *testing.T) {
	home := t.TempDir()
	for _, tc := range []struct{ provider, content string }{{"amp", "my plugin"}, {"opencode", "my plugin"}, {"agy", `{"takt-herdr":{"enabled":false}}`}, {"cursor", "invalid"}, {"copilot", `{"hooks":1}`}} {
		f := resumeFile{tc.provider, filepath.Join(home, tc.provider)}
		write(t, f.path, tc.content)
		for _, exe := range []string{"/opt/takt", ""} {
			if changed, _ := f.edit(exe); changed {
				t.Fatal("overwrote personal file", f.provider)
			}
			got, _ := os.ReadFile(f.path)
			if string(got) != tc.content {
				t.Fatal("changed personal file", f.provider)
			}
		}
	}
}
