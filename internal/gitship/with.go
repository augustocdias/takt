package gitship

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"takt.now/takt/internal/model"
)

// A job can build against other local repositories (takt run --with,
// takt.yml with:): each is shipped like the job's own checkout and checked
// out where it sits relative to it on the submitting machine. Takt finds
// the deepest folder that holds them all (their common root) and recreates
// the layout below it in the job's root: an app at src/app with a library
// at src/lib becomes <job root>/app and <job root>/lib, so the app's
// "../lib" is the library in the job too. A library elsewhere
// (src/app with libs/lib) works the same way, one level up: <job
// root>/src/app and <job root>/libs/lib.

// Layout places repoRoot and the repositories in with (their top-level
// folders, absolute, each once) under one job root. It returns each one's
// place there, slash-separated: repoPath for repoRoot, withPaths in with's
// order. With no with repositories the checkout is the root itself
// (repoPath ""). It refuses repositories inside one another, and ones whose
// only common folder is the filesystem's root (or that are on different
// drives): the job would recreate the whole path from the root, which is
// never what a relative path between repositories means.
func Layout(repoRoot string, with []string) (repoPath string, withPaths []string, err error) {
	if len(with) == 0 {
		return "", nil, nil
	}
	repoRoot = filepath.Clean(repoRoot)
	common := repoRoot
	for _, w := range with {
		w = filepath.Clean(w)
		switch {
		case w == repoRoot:
			return "", nil, fmt.Errorf("--with %s is the job's own repository; it ships anyway", w)
		case within(w, repoRoot):
			return "", nil, fmt.Errorf("--with %s is inside the job's own repository %s; it ships with it when git tracks it (a submodule), or move it beside the repository", w, repoRoot)
		case within(repoRoot, w):
			return "", nil, fmt.Errorf("the job's repository %s is inside --with %s; run the job from %s instead", repoRoot, w, w)
		}
		common = commonDir(common, w)
		if common == "" || filepath.Dir(common) == common {
			return "", nil, fmt.Errorf("--with %s and %s share no folder but the filesystem's root; keep the repositories under one folder (as src/app and src/lib)", w, repoRoot)
		}
	}
	rel := func(p string) string {
		r, _ := filepath.Rel(common, filepath.Clean(p))
		return filepath.ToSlash(r)
	}
	repoPath = rel(repoRoot)
	names := map[string]string{}
	for i, w := range with {
		for j := range i {
			if within(w, with[j]) || within(with[j], w) {
				return "", nil, fmt.Errorf("--with %s and --with %s are inside one another; give only the outer one", with[j], w)
			}
		}
		p := rel(w)
		name := model.WithEnvName(p)
		if other, dup := names[name]; dup {
			return "", nil, fmt.Errorf("--with %s and --with %s would both be %s in the job; rename one folder", other, w, name)
		}
		names[name] = w
		withPaths = append(withPaths, p)
	}
	return repoPath, withPaths, nil
}

// within says whether p is strictly inside dir.
func within(p, dir string) bool {
	r, err := filepath.Rel(dir, p)
	return err == nil && r != "." && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// commonDir is the deepest folder holding both a and b (cleaned absolute
// paths), "" when there is none (different drives).
func commonDir(a, b string) string {
	if !strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b)) {
		return ""
	}
	for d := a; ; d = filepath.Dir(d) {
		if d == b || within(b, d) {
			return d
		}
		if filepath.Dir(d) == d {
			return d
		}
	}
}

// ValidPlace says whether p, a place under a job's root from a job
// someone sent, stays inside that root: relative, slash-separated, clean.
func ValidPlace(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if strings.EqualFold(strings.TrimRight(part, ". "), ".git") || strings.Contains(part, ":") {
			return false
		}
	}
	return filepath.IsLocal(filepath.FromSlash(p)) && p != "" && p != "." && !strings.Contains(p, "\\") && !path.IsAbs(p) && path.Clean(p) == p &&
		p != ".." && !strings.HasPrefix(p, "../") && filepath.VolumeName(filepath.FromSlash(p)) == ""
}

// Submodules lists the submodules checked out in repoRoot, slash-separated
// from its top level. One that isn't initialized has nothing to ship.
func Submodules(repoRoot string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(repoRoot, ".gitmodules")); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out, err := exec.Command("git", "-C", repoRoot, "submodule", "foreach", "--quiet", "--recursive", `printf '%s\0' "$displaypath"`).Output()
	if err != nil {
		return nil, fmt.Errorf("git submodule foreach: %w", err)
	}
	var paths []string
	for _, p := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if p == "" {
			continue
		}
		if !ValidPlace(p) {
			return nil, fmt.Errorf("invalid submodule path %q", p)
		}
		dir := filepath.Join(repoRoot, filepath.FromSlash(p))
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, err
		}
		root, err := filepath.EvalSymlinks(repoRoot)
		if err != nil || !within(real, root) {
			return nil, fmt.Errorf("submodule %q leaves the checkout", p)
		}
		paths = append(paths, p)
	}
	return paths, nil
}
