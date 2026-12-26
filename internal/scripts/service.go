package scripts

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/execpath"
	"github.com/mrz1836/nilbox/internal/flight"
	"github.com/mrz1836/nilbox/internal/gitread"
	"github.com/mrz1836/nilbox/internal/integrationprefs"
	"github.com/mrz1836/nilbox/internal/integrations"
	"github.com/mrz1836/nilbox/internal/localrepos"
	"github.com/mrz1836/nilbox/internal/logging"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/shellenv"
	"github.com/mrz1836/nilbox/internal/uierr"
)

// Clones finds the clones in the repository locations: Roots is the clone root and the
// other locations as set now, Dirs lists the clones in them, reading no git
// (localrepos.Roots.Clones), and Origin reads which GitHub repository a clone's origin is,
// if any. Core adapts the settings and localrepos.
type Clones interface {
	Roots(ctx context.Context) (localrepos.Roots, error)
	Dirs(ctx context.Context, roots localrepos.Roots) ([]string, error)
	Origin(ctx context.Context, dir string) (name repo.Name, onGitHub bool, err error)
}

// Git reads which branch a clone is on, and origin's default branch as the clone last
// learned it, from its own refs and never asking origin: *gitread.Git.
type Git interface {
	CurrentBranch(ctx context.Context, dir string) (string, error)
	OriginHead(ctx context.Context, dir string) (string, error)
}

// BranchGit reads what a clone's branch status and its pull need, through gitread's
// allowlist: the branch the clone is on, what it follows, what git is in the middle of,
// whether its index is locked, its commits and origin's branch as the clone keeps them,
// and origin's one branch the clone's follows, which RemoteBranch asks origin for with one
// ls-remote of that branch alone, every one of gitread's guards applied; RemoteSetup works
// out what the pull runs with under those same guards, gitread's own git included, and
// CloneConfig checks the clone's own config as it does: *gitread.Git.
type BranchGit interface {
	CurrentBranch(ctx context.Context, dir string) (string, error)
	Upstream(ctx context.Context, dir, branch string) (gitread.Upstream, error)
	InProgress(ctx context.Context, dir string) (gitread.Operation, error)
	LocalBranch(ctx context.Context, dir, branch string) (string, error)
	TrackingBranch(ctx context.Context, dir, branch string) (string, error)
	HasCommit(ctx context.Context, dir, oid string) (bool, error)
	IsAncestor(ctx context.Context, dir, oid, of string) (bool, error)
	CommitsBetween(ctx context.Context, dir, from, to string) (int, error)
	RemoteBranch(ctx context.Context, dir, branch string) (string, error)
	IndexLocked(ctx context.Context, dir string) (bool, error)
	RemoteSetup(ctx context.Context, dir string) (gitread.Setup, error)
	CloneConfig(ctx context.Context, dir string) error
	Changes(ctx context.Context, dir string) ([]gitread.Change, error)
}

// DefaultBranches reads the default branch the app last stored for a repository, "" when
// it stored none. Core adapts the inbox's store.
type DefaultBranches interface {
	DefaultBranch(ctx context.Context, name repo.Name) (string, error)
}

// ToolSource reads what the app knows of the tools: magex, and whether mage-x and
// go-pre-commit are on. Core adapts the integrations service, with ToolsOf. It never
// fails: a tool it can't read is missing, and off.
type ToolSource interface {
	Tools(ctx context.Context) Tools
}

// Settings reads the integrations' settings: which sources Repo scripts lists, and where
// runs go. Core adapts the settings.
type Settings interface {
	Integrations(ctx context.Context) (integrationprefs.Config, error)
}

// Runs starts a run: the scriptrun engine.
type Runs interface {
	Start(ctx context.Context, spec scriptrun.Spec) (int64, error)
}

// RunHistory reads runs back from the runner's history: the scriptrun Service.
type RunHistory interface {
	Runs(ctx context.Context, filter scriptrun.Filter) ([]scriptrun.Run, error)
}

// Config holds a Service's dependencies. Clones is required; a run also needs Runs, trust
// the database, and a branch's status and its pull BranchGit.
type Config struct {
	Clones    Clones
	Git       Git
	BranchGit BranchGit
	Branches  DefaultBranches
	Tools     ToolSource
	Settings  Settings
	Runs      Runs
	History   RunHistory

	// DB holds script_trust and user_scripts.
	DB *sql.DB

	// Env returns the login shell's environment, and whether it was read
	// (shellenv.Reader.Env): runs get it, and ${env:…} reads it. It defaults to the app's
	// own. Shell returns the user's login shell, which runs a shell command
	// (shellenv.Reader.Shell); it defaults to $SHELL, or /bin/sh.
	Env   func() ([]string, bool)
	Shell func() string

	// Runner returns what runs magex's help:commands with env, in the folder dir: a
	// scratch folder of the app's own, made under Scratch ("" is the system's temporary
	// folder). It defaults to an execpath.Exec with env and dir.
	Runner  func(env []string, dir string) execpath.Runner
	Scratch string

	Home   string
	Clock  clock.Clock
	Logger *slog.Logger

	// Changed is told after every change to the user's own scripts, a script saved,
	// deleted, or copied, so what names one, as a routine's step does, follows it: a
	// routine that runs a script renamed writes its new name. Optional.
	Changed func(context.Context)

	// Working says who works in the clone at dir itself, never in one of its worktrees, as
	// in "Claude is running there", or "" for no one, so a pull after a merge
	// (MergePulls) leaves the clone's files alone. Optional.
	Working func(ctx context.Context, dir string) (string, error)

	// Pulled is told the folder of each clone a pull ran in, once the pull has ended and let
	// go of it, however it went, so what is shown of the clone is read again. It must return
	// promptly. Optional.
	Pulled func(dir string)
}

// Service lists each clone's scripts and runs them, asking first for a command from the
// repository's own files. The window binds it.
type Service struct {
	clones    Clones
	git       Git
	branchGit BranchGit
	branches  DefaultBranches
	tools     ToolSource
	settings  Settings
	runs      Runs
	history   RunHistory
	trust     trustStore
	yours     yourStore
	env       func() ([]string, bool)
	shell     func() string
	runner    func(env []string, dir string) execpath.Runner
	scratch   string
	home      string
	clock     clock.Clock
	logger    *slog.Logger
	changed   func(context.Context)
	working   func(ctx context.Context, dir string) (string, error)

	// pulledClone is Config.Pulled.
	pulledClone func(dir string)

	// listing lists one copy of magex's built-ins at a time, and asking asks one clone's
	// origin for its branches at a time.
	listing flight.Group[builtins]
	asking  flight.Group[keptHead]

	// mu guards the built-ins listed per copy of magex, the magefiles read per clone, and
	// the origins RepoNames read per clone, each with the fingerprint it was read at; and
	// per clone, origin's branches as last asked, and the branch its last status was worked
	// out on, which a pull must still be on.
	mu      sync.Mutex
	listed  map[string]listedBuiltins
	mages   map[string]keptMagefiles
	origins map[string]keptOrigin
	heads   map[string]keptHeads
	shown   map[string]string
}

// keptMagefiles is a clone's magefiles as last read, and what they looked like then.
type keptMagefiles struct {
	look  string
	files magefiles
}

// NewService returns a Service over cfg.
func NewService(cfg Config) *Service {
	s := &Service{
		clones: cfg.Clones, git: cfg.Git, branchGit: cfg.BranchGit, branches: cfg.Branches, tools: cfg.Tools,
		settings: cfg.Settings, runs: cfg.Runs, history: cfg.History, trust: newTrustStore(cfg.DB, cfg.Clock),
		yours: newYourStore(cfg.DB, cfg.Clock), env: cfg.Env, shell: cfg.Shell, runner: cfg.Runner,
		scratch: cfg.Scratch, home: cfg.Home, clock: clock.Or(cfg.Clock), logger: logging.Or(cfg.Logger), changed: cfg.Changed,
		working: cfg.Working, pulledClone: cfg.Pulled,
		listed: map[string]listedBuiltins{}, mages: map[string]keptMagefiles{}, origins: map[string]keptOrigin{},
		heads: map[string]keptHeads{}, shown: map[string]string{},
	}

	if s.env == nil {
		s.env = func() ([]string, bool) { return os.Environ(), true }
	}

	if s.shell == nil {
		s.shell = appShell
	}

	if s.runner == nil {
		s.runner = func(env []string, dir string) execpath.Runner { return execpath.Exec{Env: env, Dir: dir} }
	}

	return s
}

// appShell is $SHELL from the app's own environment when it is absolute, else /bin/sh.
func appShell() string {
	if sh := shellenv.Lookup(os.Environ(), "SHELL"); filepath.IsAbs(sh) {
		return sh
	}

	return chainShell
}

// Repos returns the clones in the repository locations, for the page's picker: the ones a
// script ran in most recently first, then the rest by name. Two clones of the same name,
// ignoring case, in different locations are told apart by their folder: "example-repo
// (~/work)".
func (s *Service) Repos(ctx context.Context) ([]Clone, error) {
	l, err := s.folders().List(ctx)
	if err != nil {
		return nil, err
	}

	recent := s.recent(ctx)
	out := clonesOf(l.Dirs, s.home)

	slices.SortStableFunc(out, func(a, b Clone) int {
		ra, okA := recent[a.Dir]
		if !okA {
			ra = len(recent)
		}

		rb, okB := recent[b.Dir]
		if !okB {
			rb = len(recent)
		}

		return cmp.Or(cmp.Compare(ra, rb), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.Name, b.Name))
	})

	return out, nil
}

// clonesOf names each of dirs for the picker: its folder's name, with its parent folder,
// with ~, after a name another clone shares, ignoring case.
func clonesOf(dirs []string, home string) []Clone {
	count := make(map[string]int, len(dirs))
	for _, d := range dirs {
		count[strings.ToLower(filepath.Base(d))]++
	}

	out := make([]Clone, 0, len(dirs))

	for _, d := range dirs {
		name := filepath.Base(d)
		if count[strings.ToLower(name)] > 1 {
			name += " (" + paths.Tilde(filepath.Dir(d), home) + ")"
		}

		out = append(out, Clone{Name: name, Dir: paths.Tilde(d, home)})
	}

	return out
}

// List returns Repo scripts for the clone at dir, as the picker lists it, with ~: its
// sources in the page's order, as the settings turn them on, each script with what
// running it asks first, or the page marked off while the scripts are. The user's own
// scripts are the ones whose scope includes the clone: every clone, one with a go.mod at
// its root, or the clones of the repositories they chose, by its origin, in any case. It
// runs nothing in the clone: its files are read, and magex's built-ins are listed in a
// folder of the app's own, once per copy of magex, a list that failed included, until
// refresh.
func (s *Service) List(ctx context.Context, dir string, refresh bool) (Page, error) {
	c, err := s.cloneAt(ctx, dir)
	if err != nil {
		return Page{}, err
	}

	cfg, err := s.config(ctx)
	if err != nil {
		return Page{}, err
	}

	tools := s.toolsNow(ctx)
	page := Page{
		Repo: repoText(c.name), Name: c.display(), Dir: paths.Tilde(c.dir, s.home), Switches: cfg.ScriptSources,
		Variables: Variables(), Sections: []Section{},
	}

	if page.Why = scriptsOff(cfg, tools); page.Why != "" {
		page.Off = true

		return page, nil
	}

	if refresh {
		s.forgetBuiltins(tools.Magex)
	}

	records, err := s.trust.forRepo(ctx, c.name)
	if err != nil {
		return Page{}, err
	}

	page.Branch, page.FromBranch = s.branch(ctx, c)

	for _, src := range Sources() {
		page.Sections = append(page.Sections, s.section(ctx, c, src, cfg, tools.Magex, records))
	}

	return page, nil
}

// recent ranks the clones scripts ran in, by folder with ~: 0 for the newest run's.
func (s *Service) recent(ctx context.Context) map[string]int {
	out := map[string]int{}

	if s.history == nil {
		return out
	}

	runs, err := s.history.Runs(ctx, scriptrun.Filter{Kinds: []scriptrun.Kind{scriptrun.KindScript}})
	if err != nil {
		s.logger.WarnContext(ctx, "couldn't read the script runs", "error", err)
	}

	for _, r := range runs { // newest first
		if _, seen := out[r.Dir]; !seen {
			out[r.Dir] = len(out)
		}
	}

	return out
}

// section reads one source's scripts in the clone for the page.
func (s *Service) section(ctx context.Context, c clone, src Source, cfg integrationprefs.Config, tool ToolFacts,
	records map[trustKey]trustRecord,
) Section {
	sec := Section{Source: src, Title: sourceTitle(src), Entries: []Entry{}, Common: []string{}}

	switch {
	case sourceOff(cfg, src) != "":
		sec.Off = true

		return sec
	case src == SourceMagex && !tool.Usable():
		sec.Note = tool.why()

		return sec
	case src == SourceMagex:
		sec.Note = "magex targets run the repository's own code and its .github/env settings, as any build does."
	}

	got, err := s.read(ctx, c, src, tool, false)
	sec.Found, sec.Error = got.found, uierr.Message(err)

	for _, sc := range got.scripts {
		sec.Entries = append(sec.Entries, withTrust(sc, records, c.display()))
	}

	for _, name := range commonTargets() {
		if got.builtins.names[name] {
			sec.Common = append(sec.Common, ref(SourceMagex, name))
		}
	}

	return sec
}

// sourceRead is one source as read: whether the clone has it, its scripts, and for magex
// its built-ins.
type sourceRead struct {
	found    bool
	scripts  []script
	builtins builtins
}

// read reads src's scripts in the clone c. fresh reads the magefiles from their bytes, as
// a run does, rather than as last read; t3.json and tasks.json are read every time. An
// error says why the source, or part of it, couldn't be read.
func (s *Service) read(ctx context.Context, c clone, src Source, tool ToolFacts, fresh bool) (sourceRead, error) {
	var (
		out sourceRead
		err error
	)

	switch src {
	case SourceT3:
		out.scripts, out.found, err = readT3(c.dir)
	case SourceTasks:
		out.scripts, out.found, err = readTasks(c.dir)
	case SourceMagex:
		if !tool.Usable() {
			return out, uierr.New(tool.why(), ErrCantRun)
		}

		if out.builtins, err = s.builtinsOf(ctx, tool); err != nil {
			return out, uierr.New("Couldn't list magex's targets.", err)
		}

		mf := s.magefilesOf(c.dir, fresh)
		out.found, out.scripts = true, magexScripts(out.builtins, mf)

		if mf.readErr != nil {
			err = uierr.New(magefilesMessage(mf.readErr), mf.readErr)
		}
	case SourceYours:
		out.scripts, out.found, err = s.yoursIn(ctx, c)
	}

	return out, err
}

// magefilesOf returns the clone at dir's magefiles: as last read while they look the same
// on disk, else read again; fresh always reads them again, from their bytes.
func (s *Service) magefilesOf(dir string, fresh bool) magefiles {
	look := fingerprint(dir)

	if !fresh {
		s.mu.Lock()
		kept, ok := s.mages[dir]
		s.mu.Unlock()

		if ok && kept.look == look {
			return kept.files
		}
	}

	mf := readMagefiles(dir)

	s.mu.Lock()
	s.mages[dir] = keptMagefiles{look: look, files: mf}
	s.mu.Unlock()

	return mf
}

// find returns the script called name in src, read afresh when fresh, or says it is gone.
func (s *Service) find(ctx context.Context, c clone, src Source, name string, tool ToolFacts, fresh bool,
) (script, error) {
	got, err := s.read(ctx, c, src, tool, fresh)

	for _, sc := range got.scripts {
		if sc.name == name {
			return sc, nil
		}
	}

	switch {
	case err != nil:
		return script{}, err
	case src == SourceYours:
		return script{}, s.yoursMissing(ctx, c, name)
	}

	return script{}, uierr.New(fmt.Sprintf("%q is no longer in %s.", name, sourceFile(src)),
		fmt.Errorf("%w: %s", ErrNotFound, ref(src, name)))
}

// config reads the integrations' settings.
func (s *Service) config(ctx context.Context) (integrationprefs.Config, error) {
	if s.settings == nil {
		return integrationprefs.Decode(nil), nil
	}

	cfg, err := s.settings.Integrations(ctx)
	if err != nil {
		return integrationprefs.Config{}, fmt.Errorf("read the settings: %w", err)
	}

	return cfg, nil
}

// toolsNow returns what the app knows of the tools now.
func (s *Service) toolsNow(ctx context.Context) Tools {
	if s.tools == nil {
		return Tools{}
	}

	return s.tools.Tools(ctx)
}

// tool returns what the app knows of magex now.
func (s *Service) tool(ctx context.Context) ToolFacts {
	return s.toolsNow(ctx).Magex
}

// scriptsOff says, while the Scripts integration is off, so; "" while it is on. Its
// switch's automatic is on while mage-x or go-pre-commit is.
func scriptsOff(cfg integrationprefs.Config, t Tools) string {
	sw := cfg.Switches[integrationprefs.Scripts]

	switch {
	case integrations.ScriptsOn(sw, t.MageXOn, t.GoPreCommitOn):
		return ""
	case sw == integrationprefs.SwitchOff:
		return "Scripts are turned off in Settings → Integrations."
	default:
		return "Scripts turn on with mage-x or go-pre-commit. Turn either on, or Scripts itself, in " +
			"Settings → Integrations."
	}
}

// branch returns the branch the clone is on, and that branch again when it isn't the
// repository's default, as isDefault reckons it.
func (s *Service) branch(ctx context.Context, c clone) (branch, from string) {
	if s.git == nil {
		return "", ""
	}

	branch, err := s.git.CurrentBranch(ctx, c.dir)
	if err != nil || branch == "" {
		return "", ""
	}

	if s.isDefault(ctx, c, branch) {
		return branch, ""
	}

	return branch, branch
}

// isDefault reports whether branch is the clone's repository's default branch, by the
// rule Repo scripts shares with Deps (gitread.DefaultBranch): the one the app stored, or
// else the one the clone's refs/remotes/origin/HEAD names, or else main or master.
func (s *Service) isDefault(ctx context.Context, c clone, branch string) bool {
	is := func(name string) bool { return name == branch }

	return branch != "" && s.knownDefault(ctx, c, is) == branch
}

// defaultBranch is the clone's repository's default branch as isDefault reckons it: the
// one the app stored, or else the one the clone's refs/remotes/origin/HEAD names, or else
// the branch the clone is on when that is main or master; "" when the app can't tell.
func (s *Service) defaultBranch(ctx context.Context, c clone) string {
	current := ""

	if s.git != nil {
		if branch, err := s.git.CurrentBranch(ctx, c.dir); err == nil {
			current = branch
		}
	}

	return s.knownDefault(ctx, c, func(name string) bool { return name == current })
}

// knownDefault is the clone's repository's default branch as gitread.DefaultBranch works
// it out without asking anyone, guess accepting the main or master the clone stands for.
func (s *Service) knownDefault(ctx context.Context, c clone, guess func(branch string) bool) string {
	var git gitread.OriginHeadReader
	if s.git != nil {
		git = s.git
	}

	return gitread.DefaultBranch(ctx, git, c.dir, s.storedDefault(ctx, c), guess)
}

// storedDefault is the default branch the app stored for the clone's repository, or "".
func (s *Service) storedDefault(ctx context.Context, c clone) string {
	if s.branches == nil || !c.name.Valid() {
		return ""
	}

	def, err := s.branches.DefaultBranch(ctx, c.name)
	if err != nil {
		return ""
	}

	return def
}

// sourceOff says, for a source the settings turn off, so; "" when it is on.
func sourceOff(cfg integrationprefs.Config, src Source) string {
	switch {
	case (src == SourceT3 || src == SourceTasks) && !cfg.ScriptSources.RepoFiles:
		return "Commands from repository files are turned off in Settings → Integrations."
	case src == SourceMagex && !cfg.ScriptSources.MagexTargets:
		return "magex targets are turned off in Settings → Integrations."
	default:
		return ""
	}
}

// sourceTitle is what the page heads a source with.
func sourceTitle(src Source) string {
	switch src {
	case SourceT3:
		return "From " + t3File
	case SourceTasks:
		return "From " + tasksFile
	case SourceMagex:
		return "magex"
	case SourceYours:
	}

	return "Yours"
}

// sourceFile names where a source's scripts are, as a sentence names it.
func sourceFile(src Source) string {
	switch src {
	case SourceT3:
		return t3File
	case SourceTasks:
		return tasksFile
	case SourceMagex:
		return "magex's targets"
	case SourceYours:
	}

	return "your scripts"
}

// clone is a clone a request names: its folder, absolute, and its origin's repository on
// GitHub, or the zero Name.
type clone struct {
	dir  string
	name repo.Name
}

// display names the clone for the user: its repository, or else its folder's name.
func (c clone) display() string {
	if c.name.Valid() {
		return c.name.String()
	}

	return filepath.Base(c.dir)
}

// folders finds the clone a request names by its folder, with ~: only a clone the
// repository locations hold is one. Its repository is its origin's.
func (s *Service) folders() localrepos.ByFolder {
	return localrepos.ByFolder{Clones: s.clones, Home: s.home, Invalid: ErrInvalidRequest, NoClone: ErrNoClone}
}

// cloneAt finds the clone a request names by its folder (see folders).
func (s *Service) cloneAt(ctx context.Context, shown string) (clone, error) {
	p, err := s.folders().At(ctx, shown)
	if err != nil {
		return clone{}, err
	}

	return clone{dir: p.Dir, name: p.Name}, nil
}

// repoText writes a repository as "owner/name", or "" for none.
func repoText(name repo.Name) string {
	if !name.Valid() {
		return ""
	}

	return name.String()
}
