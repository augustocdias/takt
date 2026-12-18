package hook

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The hook never opens the scripts a command runs: a project names its
// own (bin/ci, bash ci.sh) under move: in takt.yml. It only follows what
// the line itself changes for the commands after it.

// note keeps what c changes for the commands after it on the line: the
// directory (cd) and the variables it sets.
func (k *checker) note(c command) {
	w := c.texts()
	if len(w) == 0 {
		return
	}
	switch {
	case w[0] == "cd":
		target := "~"
		if len(w) > 1 {
			target = w[1]
		}
		k.cdAt = ""
		if d := k.resolve(target); filepath.IsAbs(d) {
			k.dir, k.cdAt = d, d
		}
		if len(c.words) > 1 {
			k.cdTyped = c.src[c.words[1].start:c.words[1].end]
		} else {
			k.cdTyped = "~"
		}
	case w[0] == "export" || assignment.MatchString(w[0]):
		args := w
		if w[0] == "export" {
			args = w[1:]
		}
		for _, a := range args {
			if !assignment.MatchString(a) {
				return // VAR=x cmd: for cmd alone
			}
		}
		for _, a := range args {
			name, val, _ := strings.Cut(a, "=")
			if v, ok := k.expand(val); ok {
				k.vars[name] = v
			}
			if !slices.Contains(k.exported, name) {
				k.exported = append(k.exported, name)
			}
		}
	}
}

var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// expand replaces $NAME, ${NAME} and a leading ~ in s with what the line
// set (or HOME); ok is false when s refers to anything it can't know.
func (k *checker) expand(s string) (string, bool) {
	if strings.Contains(s, "$(") || strings.Contains(s, "`") {
		return "", false
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		s = "$HOME" + s[1:]
	}
	ok := true
	s = varRef.ReplaceAllStringFunc(s, func(ref string) string {
		name := strings.Trim(ref, "${}")
		if v, set := k.vars[name]; set {
			return v
		}
		if name == "HOME" {
			if h, err := os.UserHomeDir(); err == nil {
				return h
			}
		}
		ok = false
		return ""
	})
	return s, ok && !strings.Contains(s, "$")
}

// resolve is the file p names, from the line's directory; "" when it
// can't tell.
func (k *checker) resolve(p string) string {
	p, ok := k.expand(p)
	if !ok || p == "" {
		return ""
	}
	if filepath.IsAbs(p) || k.dir == "" {
		return filepath.Clean(p)
	}
	return filepath.Join(k.dir, p)
}
