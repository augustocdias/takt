package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLauncherProfiles(t *testing.T) {
	home := filepath.Join(t.TempDir(), "user's home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("SHELL", "/bin/bash")
	targets := profiles(home, userShell())
	if len(targets) == 0 {
		t.Fatal("missing startup files")
	}
	file := targets[0].path
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const user = "# user preferences\n"
	if err := os.WriteFile(file, []byte(user), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := InstallLaunchers(home, filepath.Join(home, "bin", "takt")); err != nil {
			t.Fatal(i, err)
		}
		if !LaunchersInstalled(home) {
			t.Fatal("missing launchers")
		}
		data, _ := os.ReadFile(file)
		if strings.Count(string(data), launcherMark) != 1 || !strings.HasPrefix(string(data), user) {
			t.Fatalf("profile %q", data)
		}
	}
	if notes := removeLaunchers(home); len(notes) > 0 {
		t.Fatal(notes)
	}
	b, err := os.ReadFile(file)
	if err != nil || string(b) != user || LaunchersInstalled(home) {
		t.Fatal("personal profile not restored", string(b), err)
	}
}

func TestLauncherDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shells")
	}
	for _, shell := range []string{"bash", "fish", "zsh", "dash"} {
		t.Run(shell, func(t *testing.T) {
			exe, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(err)
			}
			home := filepath.Join(t.TempDir(), "user's home")
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("ZDOTDIR", home)
			t.Setenv("SHELL", exe)
			if err := InstallLaunchers(home, filepath.Join(home, "takt")); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(home, "bin")
			if err := os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			// Install the agents *after* Takt. The menu must see only real executables.
			for _, name := range agentCommands {
				if name == "amp" {
					continue
				}
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf '%s' \"$1\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			line := "command -v amp && exit 42; command -v pi; command pi 'a $ *'"
			if shell == "fish" {
				line = "command -sq amp; and exit 42; command -s pi; command pi 'a $ *'"
			}
			if shell == "dash" {
				line = ". \"$HOME/.profile\"; " + line
			}
			c := exec.Command(exe, "-ic", line)
			c.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "ZDOTDIR=" + home, "PATH=" + bin, "TERM=dumb"}
			c.Dir = home
			out, err := c.Output()
			if err != nil || !strings.Contains(string(out), filepath.Join(home, launcherDir, "pi", "pi")+"\na $ *") {
				t.Fatalf("%v: %q", err, out)
			}
			t.Setenv("PATH", filepath.Join(home, launcherDir, "pi")+":"+bin)
			argv := []string{filepath.Join(home, launcherDir, "pi", "pi")}
			UnwrapAgent(home, argv)
			if argv[0] != "pi" || os.Getenv("PATH") != bin {
				t.Fatalf("nested launcher %v %q", argv, os.Getenv("PATH"))
			}
		})
	}
}

func TestLauncherPersonalFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix profile")
	}
	home := t.TempDir()
	t.Setenv("SHELL", "bash")
	path := filepath.Join(home, launcherDir, "pi", "pi")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0700); err != nil {
		t.Fatal(err)
	}
	if InstallLaunchers(home, "/usr/bin/takt") == nil {
		t.Fatal("claimed personal launcher")
	}
	removeLaunchers(home)
	if b, err := os.ReadFile(path); err != nil || string(b) != "mine" {
		t.Fatalf("lost personal file %q %v", b, err)
	}
}

func TestLauncherUpgradePreservesEdits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SHELL", "bash")
	for _, version := range []string{"old", "new"} {
		if err := InstallLaunchers(home, filepath.Join(home, version, "takt")); err != nil {
			t.Fatal(err)
		}
	}
	p := profiles(home, userShell())[0]
	path := filepath.Join(home, launcherDir, "activate."+p.shell)
	data, err := os.ReadFile(path)
	if err != nil || !managed(string(data)) {
		t.Fatal("missing managed activation", err)
	}
	edited := string(data) + "# my edit\n"
	if err := os.WriteFile(path, []byte(edited), 0700); err != nil {
		t.Fatal(err)
	}
	if LaunchersInstalled(home) || InstallLaunchers(home, filepath.Join(home, "new", "takt")) == nil {
		t.Fatal("claimed edited activation")
	}
	removeLaunchers(home)
	if got, err := os.ReadFile(path); err != nil || string(got) != edited {
		t.Fatal("removed edited activation", err)
	}
}

func TestCoreLoginCapture(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix login shells")
	}
	for _, shell := range []string{"fish", "bash", "zsh", "dash"} {
		t.Run(shell, func(t *testing.T) {
			exe, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(err)
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("ZDOTDIR", home)
			t.Setenv("SHELL", exe)
			if err := InstallLaunchers(home, filepath.Join(home, "takt")); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(home, "bin")
			write(t, filepath.Join(bin, "codex"), "#!/bin/sh\n")
			if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
				t.Fatal(err)
			}
			files := profiles(home, shell)
			line := ". " + quoteShell(files[len(files)-1].path) + "; command -v codex"
			if shell == "fish" {
				line = "command -s codex"
			}
			for _, tc := range []struct{ env, want string }{
				{"", bin}, {"HC_LOGIN_CAPTURE=/bin/hc", filepath.Join(home, launcherDir, "codex")},
			} {
				c := exec.Command(exe, "-c", line)
				c.Env = []string{"HOME=" + home, "PATH=" + bin, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "ZDOTDIR=" + home}
				if tc.env != "" {
					c.Env = append(c.Env, tc.env)
				}
				out, err := c.CombinedOutput()
				if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), filepath.Join(tc.want, "codex")) {
					t.Fatalf("%s %q %v", tc.env, out, err)
				}
			}
		})
	}
}
