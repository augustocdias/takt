package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"takt.now/takt/internal/accounts"
)

func runAccounts(args []string) {
	action := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	switch action {
	case "edit-instructions":
		noArgs("accounts", args)
		if err := editInstructions(); err != nil {
			fatal(err)
		}
	case "skip-permissions":
		if len(args) != 2 {
			fatal(usageErr("accounts", "give the agent and on or off"))
		}
		if err := accounts.SetSkip(args[0], args[1]); err != nil {
			fatal(err)
		}
	case "manage":
		if len(args) == 0 {
			fmt.Println("Providers: claude, codex, grok, copilot, agy, opencode, pi, cursor, amp")
			fmt.Print("Add account for provider > ")
			var name string
			if _, err := fmt.Scanln(&name); err != nil {
				return
			}
			args = []string{"add", name}
		}
		if len(args) == 2 && args[0] == "add" {
			args = append(args, "")
		}
		if len(args) != 3 {
			fatal(usageErr("accounts", "choose add, login or remove and a provider"))
		}
		if err := accounts.Manage(args[0], args[1], args[2]); err != nil {
			fatal(err)
		}

	case "list", "refresh":
		fs := newFlags("accounts")
		asJSON := defineJSONFlag(fs)
		parseFlags("accounts", fs, args)
		noArgs("accounts", fs.Args())
		snapshot, err := accounts.List(context.Background(), action == "refresh")
		if err != nil {
			fatal(err)
		}
		if *asJSON {
			printJSON(snapshot)
			return
		}
		if len(snapshot.Providers) == 0 {
			fmt.Println("No agent profiles found on this machine.")
		}
		for _, p := range snapshot.Providers {
			fmt.Print(p.Name)
			if p.Auto {
				fmt.Print(" (automatic switching on)")
			}
			fmt.Println()
			for _, a := range p.Accounts {
				prefix := " "
				if p.Active == a.ID {
					prefix = "*"
				}
				fmt.Printf(" %s %s", prefix, a.ID)
				if a.Name != a.ID {
					fmt.Print(" ", a.Name)
				}
				if a.Plan != "" {
					fmt.Print(" ", a.Plan)
				}
				if len(a.Windows) > 0 || a.Credits != nil {
					fmt.Print("  ", a.Usage.String())
				}
				if a.Stale && a.Updated != "" {
					fmt.Print("  Last reading " + a.Updated)
				}
				if a.Warning != "" && !(a.Warning == accounts.SavedLimits && a.Updated != "") {
					fmt.Print("  ", a.Warning)
				}
				fmt.Println()
			}
			if p.Switchable {
				fmt.Println("   " + p.Impact)
			}
		}
	case "add":
		if len(args) < 2 {
			fatal(usageErr("accounts", "give the provider and new account name"))
		}
		fs := newFlags("accounts")
		home := fs.String("home", "", "Use an existing agent profile directory")
		bin := fs.String("bin", "", "Use an account-specific launcher")
		parseFlags("accounts", fs, args[2:])
		noArgs("accounts", fs.Args())
		dir, err := accounts.Add(args[0], args[1], *home, *bin)
		if err != nil {
			fatal(err)
		}
		if dir != "" {
			fmt.Println("Profile directory", dir)
		}
		fmt.Printf("Select with takt accounts use %s %s, then sign in through the agent.\n", args[0], args[1])
	case "rename":
		if len(args) < 3 {
			fatal(usageErr("accounts", "give the provider, the account and its new name"))
		}
		id, err := accounts.Rename(args[0], args[1], strings.Join(args[2:], " "))
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Renamed. Select it with takt accounts use %s %s.\n", args[0], id)
	case "remove", "order", "use", "auto":
		if len(args) < 2 {
			fatal(usageErr("accounts", "give the provider and account name or setting"))
		}
		if err := accounts.Change(action, args[0], args[1:]); err != nil {
			fatal(err)
		}
		if action == "remove" {
			fmt.Println("Removed the account from Takt. Its files are unchanged.")
		}
	case "record":
		if len(args) < 1 || len(args) > 2 {
			fatal(usageErr("accounts", "give a provider and optionally an account name"))
		}
		id := ""
		if len(args) == 2 {
			id = args[1]
		}
		data, err := io.ReadAll(io.LimitReader(os.Stdin, (1<<20)+1))
		if err != nil || len(data) > 1<<20 {
			fatal(usageErr("accounts", "expected a usage record of at most 1 MiB"))
		}
		usage, err := accounts.Record(args[0], id, data)
		if err != nil {
			fatal(err)
		}
		if len(usage.Windows) > 0 || usage.Credits != nil {
			fmt.Println(usage.String())
		}
	default:
		fatal(usageErr("accounts", "choose list, refresh, add, remove, use, auto, order or record"))
	}
}

// Prefer shared instructions when installed, otherwise edit existing Codex rules.
func instructionsPath(home string) (string, error) {
	shared := filepath.Join(home, ".agents", "AGENTS.md")
	for _, file := range []string{shared, filepath.Join(home, ".codex", "AGENTS.md")} {
		if _, err := os.Stat(file); err == nil {
			return file, nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	return shared, nil
}

func editInstructions() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path, err := instructionsPath(home)
	if err != nil {
		return err
	}
	editors := []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "nvim", "vim", "nano", "vi"}
	if runtime.GOOS == "windows" {
		editors = append(editors, "edit.exe", "notepad.exe")
	}
	for _, editor := range editors {
		if editor == "" {
			continue
		}
		bin, err := exec.LookPath(editor)
		if err != nil || !filepath.IsAbs(bin) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		cmd := exec.Command(bin, path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	return fmt.Errorf("set EDITOR to a terminal editor executable on this computer")
}
