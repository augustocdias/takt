// Package desktop installs Herdr's local extension without changing layouts.
package desktop

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed mods/takt/main.js mods/takt/mod.json mods/takt/mark-*.svg mods/takt/icon-*.svg
var Files embed.FS

func appHome(home string) string {
	if base := os.Getenv("HERDR_APP_HOME"); base != "" {
		return base
	}
	return filepath.Join(home, ".config", "herdr-app")
}

// Ensure follows Herdr's local profile, including when a user installs
// Herdr after Takt. An explicit uninstall survives upgrades.
func Ensure(home string) error {
	base := appHome(home)
	if !filepath.IsAbs(base) {
		return fmt.Errorf("need an absolute config folder")
	}
	if fi, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	} else if !fi.IsDir() {
		return fmt.Errorf("not a folder: %s", base)
	}
	if _, err := os.Stat(filepath.Join(base, ".takt-panel-disabled")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err := configure(base, true)
	return err
}

func Configure(home string, install bool) (string, error) {
	base := appHome(home)
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("need an absolute config folder")
	}
	path, err := configure(base, install)
	if err != nil {
		return "", err
	}
	const disabled = ".takt-panel-disabled"
	if install {
		if err := os.Remove(filepath.Join(base, disabled)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	} else if _, err := os.Stat(base); err == nil {
		if err := writeAtomic(base, disabled, []byte("Run takt panel install desktop to enable.\n")); err != nil {
			return "", err
		}
	}
	return path, nil
}

func configure(base string, install bool) (string, error) {
	path := filepath.Join(base, "mods", "takt")
	bundle, err := fs.Sub(Files, "mods/takt")
	if err != nil {
		return "", err
	}
	return path, SyncBundle(path, bundle, install, nil)
}

// The digest tracks exactly which files this installer wrote. Refuse an
// upgrade or removal if a user edited them or already has a mod by this name.
const receipt = ".takt-installed"

func owned(path string, src []fs.DirEntry) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("not a folder: %s", path)
	}

	// Herdr writes editor support files into each mod. Ignore those when
	// checking ownership so an uninstalled mod can be installed again.
	marker := filepath.Join(path, receipt)
	fi, err := os.Lstat(marker)
	missing := errors.Is(err, os.ErrNotExist)
	// A file the bundle has and the folder lacks is one a newer Takt adds:
	// the receipt covers the files that are there.
	var present []fs.DirEntry
	for _, entry := range src {
		info, err := os.Lstat(filepath.Join(path, entry.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if missing || err != nil || !info.Mode().IsRegular() {
			return false, fmt.Errorf("leaving existing files at %s untouched", path)
		}
		present = append(present, entry)
	}
	if missing {
		return false, nil
	}
	if err != nil || !fi.Mode().IsRegular() {
		return false, fmt.Errorf("unexpected installer receipt at %s", path)
	}
	digest, err := digestFiles(os.DirFS(path), present)
	got, readErr := os.ReadFile(marker)
	if err != nil || readErr != nil || !bytes.Equal(got, digest) {
		return false, fmt.Errorf("leaving edited files at %s untouched", path)
	}
	return true, nil
}

func SyncBundle(path string, bundle fs.FS, install bool, unlink func() error) error {
	src, err := fs.ReadDir(bundle, ".")
	if err != nil {
		return err
	}
	installed, err := owned(path, src)
	if err != nil {
		return err
	}
	if !install {
		if unlink != nil {
			if err := unlink(); err != nil {
				return err
			}
		}
		if !installed {
			return nil
		}
		for _, e := range src {
			if err := os.Remove(filepath.Join(path, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if err := os.Remove(filepath.Join(path, receipt)); err != nil {
			return err
		}
		if rest, err := os.ReadDir(path); err != nil || len(rest) != 0 {
			return err
		}
		return os.Remove(path)
	}
	digest, err := digestFiles(bundle, src)
	if err != nil {
		return err
	}
	if installed {
		if got, err := os.ReadFile(filepath.Join(path, receipt)); err == nil && bytes.Equal(got, digest) {
			return nil
		}
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	for _, e := range src {
		b, err := fs.ReadFile(bundle, e.Name())
		if err != nil {
			return err
		}
		if err := writeAtomic(path, e.Name(), b); err != nil {
			return err
		}
	}
	return writeAtomic(path, receipt, digest)
}

func digestFiles(fsys fs.FS, entries []fs.DirEntry) ([]byte, error) {
	h := sha256.New()
	for _, entry := range entries {
		name := entry.Name()
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(h, "%s %x\n", name, sha256.Sum256(b))
	}
	return []byte(fmt.Sprintf("%x\n", h.Sum(nil))), nil
}

func writeAtomic(dir, name string, b []byte) error {
	f, err := os.CreateTemp(dir, ".takt-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
