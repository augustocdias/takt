package accounts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ProfileHome describes a local profile. Never include these paths in panel data.
type ProfileHome struct {
	ID, Dir string
}

// ProfileHomes lists the directories whose hook settings Takt can inspect.
// Custom executable launchers manage their own environment.
func ProfileHomes(providerID string) ([]ProfileHome, error) {
	a, err := provider(providerID)
	if err != nil {
		return nil, err
	}
	s, err := open()
	if err != nil {
		return nil, err
	}
	var homes []ProfileHome
	if om, found := s.omarchyProfiles(a); found {
		for _, p := range om.Accounts {
			dir := s.omarchyHome(a, om, p.ID, p.Home, p.Primary)
			if dir == "" && (p.Primary || a.id == "claude" && p.ID == om.Seated) {
				dir = s.homeFor(a, profile{})
			}
			if filepath.IsAbs(dir) {
				homes = append(homes, ProfileHome{p.ID, dir})
			}
		}
		return homes, nil
	}
	r, err := s.load(a)
	if err != nil {
		return nil, err
	}
	for _, p := range r.Profiles {
		if p.Bin == "" {
			homes = append(homes, ProfileHome{p.ID, s.homeFor(a, p)})
		}
	}
	return homes, nil
}

// ApplyLaunchProfile lets automatic selection find an account with credit
// before recovery. Only switch when both accounts see the same transcripts.
// An explicit --account always wins, including after another restart.
func ApplyLaunchProfile(argv []string, selected, origin string) (string, error) {
	if origin == "" {
		return ApplyProfile(argv, selected)
	}
	if selected != "" || !validID.MatchString(origin) || len(argv) == 0 {
		return "", errors.New("invalid recovery account")
	}
	a, ok := lookup(argv[0])
	if !ok {
		return "", errors.New("unsupported provider for conversation recovery")
	}
	args := slices.Clone(argv)
	active, err := ApplyProfile(args, "")
	if err == nil && (active == origin || sharedHistory(a.id, active, origin)) {
		copy(argv, args)
		return active, nil
	}
	id, err := ApplyProfile(argv, origin)
	if err == nil {
		fmt.Fprintf(os.Stderr, "takt: resuming with the original %s account %s to access its conversation history. The default is unchanged.\n", a.name, id)
	}
	return id, err
}

func sharedHistory(providerID, active, origin string) bool {
	if providerID != "claude" && providerID != "codex" {
		return false
	}
	homes, err := ProfileHomes(providerID)
	if err != nil {
		return false
	}
	subdir := "projects"
	if providerID == "codex" {
		subdir = "sessions"
	}
	var from, to os.FileInfo
	for _, h := range homes {
		switch h.ID {
		case origin:
			from, _ = os.Stat(filepath.Join(h.Dir, subdir))
		case active:
			to, _ = os.Stat(filepath.Join(h.Dir, subdir))
		}
	}
	return from != nil && to != nil && from.IsDir() && os.SameFile(from, to)
}
