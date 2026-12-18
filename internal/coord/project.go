package coord

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"takt.now/takt/internal/config"
	"takt.now/takt/internal/container"
	"takt.now/takt/internal/gitship"
	"takt.now/takt/internal/model"
	"takt.now/takt/internal/secrets"
)

// Ship checks the fleet before inspecting the project. A failed probe
// must not look like a fleet without an MXC worker or an image.
func (cl *Client) Ship(ctx context.Context, j *model.Job) error {
	machines, err := cl.Machines(ctx)
	if err != nil {
		return fmt.Errorf("cannot check coordinator capabilities: %w", err)
	}
	machines, localOnly, err := submissionMachines(machines, cl.worker, j)
	if err != nil {
		return err
	}
	if localOnly {
		note(ctx, "Submit jobs is off for %s. Only this machine can run the job.", cl.worker)
	}
	sealed, err := ShipProject(ctx, cl, machines, j)
	if err == nil {
		j.SealedSecrets = sealed
	}
	return err
}

// ShipProject ships a clean checkout for the selected OS or project image.
// Local execution requires an explicit request. A shipment failure must
// never change the selected environment.
// Secrets are sealed to each machine's key; sealed is nil when there are none.
// The snapshot goes to the coordinator through cl: a push on its own
// machine, a bundle over HTTPS from any other.
func ShipProject(ctx context.Context, cl *Client, machines []model.Machine, j *model.Job) (sealed map[string]string, err error) {
	if j.WorkDir == "" {
		return nil, fmt.Errorf("shipping a job requires a working directory")
	}
	if err := j.ResolveExecution(); err != nil {
		return nil, err
	}
	windows := j.Needs.Windows()
	repoRoot, rerr := gitship.RepoRoot(j.WorkDir)
	cfg, cfgRoot, cfgErr := config.FindAndLoad(j.WorkDir)
	if cfgErr != nil {
		// Ignoring an invalid Windows setup can turn a VM job into a native job.
		return nil, cfgErr
	}
	if cfg != nil {
		if windows && cfg.Windows.Declared() && j.Needs.Sandbox() {
			return nil, fmt.Errorf("takt.yml windows setup requires a Windows VM. Use isolated execution or explicitly request native execution to skip setup")
		}
		for _, w := range cfg.Warnings {
			note(ctx, "%s", w)
		}
	}
	if (rerr != nil || repoRoot == "") && cfgRoot != "" {
		repoRoot = cfgRoot
	}
	if repoRoot == "" {
		if notAProject(j.WorkDir) {
			return nil, fmt.Errorf("run Takt inside a Git project. Use --here only for an intentional local command")
		}
		if missing, install := gitship.GitMissing(); missing {
			return nil, fmt.Errorf("this job needs a Git snapshot and git isn't installed on this machine: %s", install)
		}
		return nil, fmt.Errorf("%s is not in a git repository. Run inside a project or use git init there. Local commands require --here", j.WorkDir)
	}
	if err := resolvePlatform(j, machines, cfg != nil && cfg.Windows.Declared()); err != nil {
		return nil, err
	}

	var spec *model.Container
	if !j.Needs.Mac() && !windows && !j.Needs.LinuxHost() {
		image, dockerfile := "", ""
		if cfg != nil {
			image, dockerfile = cfg.Image, cfg.Dockerfile
		}
		if spec, err = container.Detect(repoRoot, image, dockerfile); err != nil {
			return nil, err
		}
		// Only a machine default has an absolute Source; project sources are relative to the checkout.
		if spec != nil && filepath.IsAbs(filepath.FromSlash(spec.Source)) {
			note(ctx, "%s has no image, so this job runs in the machine default devcontainer %s, not an offline MXC sandbox. %s", filepath.Base(repoRoot), spec.Source, container.AddImage)
		}
		if spec == nil {
			if j.Isolation == "isolated" {
				return nil, fmt.Errorf("isolated job needs a project image. %s", container.AddImage)
			}
			j.Isolation = "sandbox"
			if err := j.ResolveExecution(); err != nil {
				return nil, err
			}
			note(ctx, "%s has no image, so this job requires an offline Linux MXC sandbox. %s", filepath.Base(repoRoot), container.AddImage)
			if !slices.ContainsFunc(machines, func(m model.Machine) bool { return m.HasFeature("linux-sandbox") && m.HasFeature("mxc") }) {
				return nil, fmt.Errorf("no Linux MXC sandbox advertised. Check the coordinator and takt capabilities, or add a project image")
			}
		}
	}

	shallow := gitship.Shallow(repoRoot)
	if shallow {
		note(ctx, "%s is a shallow clone, so the job gets its working tree without the git history (git fetch --unshallow there ships the history too)", filepath.Base(repoRoot))
	}
	snapSHA, err := gitship.SnapshotCommit(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("snapshot %s: %w", filepath.Base(repoRoot), err)
	}
	repoID := gitship.RepoID(repoRoot)
	snapRef := fmt.Sprintf("refs/takt/snap-%d", time.Now().UnixNano())
	if err := cl.PushSnapshot(ctx, repoRoot, repoID, snapRef, snapSHA); err != nil {
		return nil, fmt.Errorf("ship git snapshot: %w", err)
	}
	j.RepoID = repoID
	j.SnapshotRef = snapRef
	j.GitCommit = snapSHA
	// The default branch goes along, so checkouts have origin/main for tools
	// that compare against it (undercover, changed-files lint).
	// A shallow clone's default branch has no history to ship either.
	if branch, baseSHA := gitship.DefaultBranch(repoRoot); branch != "" && !shallow {
		if err := cl.PushSnapshot(ctx, repoRoot, repoID, snapRef+"-base", baseSHA); err == nil {
			j.BaseRef, j.BaseBranch = snapRef+"-base", branch
		}
	}
	if rel, relErr := filepath.Rel(repoRoot, j.WorkDir); relErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		j.WorkSubdir = rel
	}
	var withDirs []string
	if cfg != nil {
		withDirs = cfg.With
	}
	if err := shipWith(ctx, cl, repoRoot, snapRef, append(slices.Clone(withDirs), j.WithDirs...), j); err != nil {
		return nil, err
	}
	if err := shipSubmodules(ctx, cl, repoRoot, snapRef, j); err != nil {
		return nil, err
	}

	if spec != nil {
		// spec.GPU means Docker's NVIDIA runtime (--gpus all): cuda and
		// nvenc, or a bare --gpu-mem that names no capability. The other
		// capabilities get their devices on the worker. A devcontainer's
		// hostRequirements.gpu means cuda, so the job asks for it.
		asksGPU := false
		for _, f := range j.Needs.Features {
			asksGPU = asksGPU || model.IsGPUCapability(model.GPUCapability(f))
		}
		if hasAny(j.Needs.Features, "gpu", "cuda", "nvenc") || (j.Needs.GPUMemMB > 0 && !asksGPU) {
			spec.GPU = true
		}
		if spec.GPU && !hasAny(j.Needs.Features, "gpu", "cuda", "nvenc") {
			j.Needs.Features = append(j.Needs.Features, "cuda")
		}
		if cfg != nil && len(cfg.BuildSecrets) > 0 {
			declared := cfg.SecretsFor(j.NamedJob)
			spec.BuildSecrets = map[string]string{}
			for _, name := range cfg.BuildSecrets {
				if _, ok := declared[name]; !ok {
					return nil, fmt.Errorf("build_secrets: %s is not declared in secrets", name)
				}
				spec.BuildSecrets[name] = name
			}
		}
		spec.Project = gitship.ProjectKey(repoRoot)
		container.MeasureSidecars(repoRoot, spec)
		spec.ImageHash = container.ImageHash(repoRoot, spec)
		j.Container = spec
	}
	// [prepare] runs before the job, in its container or on macOS. It is
	// a POSIX shell command, which a Windows VM's cmd.exe wouldn't run.
	if cfg != nil && j.PrepareCmd == "" && !windows {
		j.PrepareCmd = cfg.Prepare.Command
	}
	// takt.yml's windows: is what the project's Windows jobs need: they run
	// in a VM from the project's own image, which has it.
	if cfg != nil && windows && cfg.Windows.Declared() {
		j.WindowsSetup = cfg.Windows.Setup
		j.WindowsEnv = nil
		for k, v := range cfg.Windows.Env {
			j.WindowsEnv = append(j.WindowsEnv, k+"="+v)
		}
		sort.Strings(j.WindowsEnv)
	}
	return sealSecrets(ctx, cfg, repoRoot, machines, j), nil
}

// shipWith snapshots each repository in dirs (takt.yml's with: and takt
// run --with; relative ones are from j.WorkDir) exactly as it ships the
// job's own, uncommitted and untracked files included, and ships it beside
// it in its repository's mirror, under a ref of its own next to snapRef. It records them on j, with where
// each sits under the job's root (gitship.Layout): there the worker checks
// each one out.
func shipWith(ctx context.Context, cl *Client, repoRoot, snapRef string, dirs []string, j *model.Job) error {
	if len(dirs) == 0 {
		return nil
	}
	var roots []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(j.WorkDir, d)
		}
		d = filepath.Clean(d)
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			return fmt.Errorf("--with %s: no such folder", d)
		}
		root, err := gitship.RepoRoot(d)
		if err != nil || root == "" {
			if missing, install := gitship.GitMissing(); missing {
				return fmt.Errorf("--with %s: git isn't installed on this machine, and Takt ships a repository's snapshot: %s, then git init there", d, install)
			}
			return fmt.Errorf("--with %s is not in a git repository; Takt ships a repository's snapshot, so run git init there", d)
		}
		if root = filepath.Clean(root); !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	repoPath, places, err := gitship.Layout(repoRoot, roots)
	if err != nil {
		return err
	}
	j.WithDirs, j.With = roots, nil
	for i, root := range roots {
		sha, err := gitship.SnapshotCommit(root)
		if err != nil {
			return fmt.Errorf("snapshot --with %s: %w", root, err)
		}
		// Each gets a ref of its own: another worktree of the job's own
		// repository (or of another --with) shares its RepoID, so its
		// mirror, and under one ref the last snapshot pushed would be
		// every checkout's.
		id, ref := gitship.RepoID(root), fmt.Sprintf("%s-with-%d", snapRef, i+1)
		if err := cl.PushSnapshot(ctx, root, id, ref, sha); err != nil {
			return fmt.Errorf("ship --with %s: %w", root, err)
		}
		j.With = append(j.With, model.WithRepo{Dir: root, Path: places[i], RepoID: id, SnapshotRef: ref, Commit: sha})
	}
	j.RepoPath = repoPath
	return nil
}

// ProjectOf is the project a job from dir names (gitship.ProjectName),
// and "" for a folder in no project: a home folder or one above it,
// outside git. The installer's first job, from the home folder, showed
// the person's name as its project.
func ProjectOf(dir string) string {
	if dir == "" {
		return ""
	}
	if notAProject(dir) {
		if root, err := gitship.RepoRoot(dir); err != nil || root == "" {
			return ""
		}
	}
	return gitship.ProjectName(dir)
}

// notAProject says whether dir is a folder no project lives in: the home
// folder, one above it, or the file system's root.
func notAProject(dir string) bool {
	dir = filepath.Clean(dir)
	if dir == filepath.Dir(dir) { // the root (or a Windows drive's)
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	home = filepath.Clean(home)
	return dir == home || strings.HasPrefix(home, dir+string(filepath.Separator))
}

// shipSubmodules ships each submodule checked out in repoRoot as it is there,
// like a --with repository, and records it on j at its place inside the job's
// own checkout: the snapshot of the checkout holds only the commit each one
// points to, not its files.
func shipSubmodules(ctx context.Context, cl *Client, repoRoot, snapRef string, j *model.Job) error {
	paths, err := gitship.Submodules(repoRoot)
	if err != nil {
		return err
	}
	for i, p := range paths {
		dir := filepath.Join(repoRoot, filepath.FromSlash(p))
		sha, err := gitship.SnapshotCommit(dir)
		if err != nil {
			return fmt.Errorf("snapshot submodule %s: %w", p, err)
		}
		id, ref := gitship.RepoID(dir), fmt.Sprintf("%s-sub-%d", snapRef, i+1)
		if err := cl.PushSnapshot(ctx, dir, id, ref, sha); err != nil {
			return fmt.Errorf("ship submodule %s: %w", p, err)
		}
		j.With = append(j.With, model.WithRepo{
			Dir: dir, Path: path.Join(j.RepoPath, p), RepoID: id, SnapshotRef: ref, Commit: sha, Submodule: true,
		})
	}
	return nil
}

// sealSecrets resolves the secrets the project's config gives j (its own
// and, for a takt.yml job, the job's) and seals them to each machine's key,
// naming them on j; nil when there are none.
func sealSecrets(ctx context.Context, cfg *config.Config, repoRoot string, machines []model.Machine, j *model.Job) map[string]string {
	if cfg == nil {
		return nil
	}
	plain, serr := config.ResolveSecrets(repoRoot, cfg.SecretsFor(j.NamedJob))
	if serr != nil {
		note(ctx, "warning: the job runs without its secrets: %v", serr)
		return nil
	}
	if len(plain) == 0 {
		return nil
	}
	names := make([]string, 0, len(plain))
	for k := range plain {
		names = append(names, k)
	}
	sort.Strings(names)
	j.SecretNames = names
	sealed := map[string]string{}
	for _, m := range machines {
		if m.PubKey != "" {
			if ct, err := secrets.Seal(m.PubKey, plain); err == nil && ct != "" {
				sealed[m.Name] = ct
			}
		}
	}
	return sealed
}

func hasAny(list []string, want ...string) bool {
	for _, have := range list {
		for _, w := range want {
			if have == w {
				return true
			}
		}
	}
	return false
}
