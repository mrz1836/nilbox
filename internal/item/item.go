package item

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
)

// Kind is what an item is: a pull request or an issue. It is stored as "pr" or "issue".
type Kind string

// The kinds of item.
const (
	KindPR    Kind = "pr"
	KindIssue Kind = "issue"
)

// maxNumberDigits caps the digits of a number in a worktree name, so the number always
// fits in an int.
const maxNumberDigits = 10

var (
	// ErrNotFound is returned for an item that is not in the local inbox.
	ErrNotFound = errors.New("item not found; refresh the inbox and try again")

	// ErrInvalidKind is returned for a kind other than "pr" or "issue".
	ErrInvalidKind = errors.New(`kind must be "pr" or "issue"`)
)

// Kinds returns every kind, pull requests first.
func Kinds() []Kind {
	return []Kind{KindPR, KindIssue}
}

// ParseKind reads a stored kind, or returns ErrInvalidKind.
func ParseKind(s string) (Kind, error) {
	if k := Kind(s); k.Valid() {
		return k, nil
	}

	return "", fmt.Errorf("%w: %q", ErrInvalidKind, s)
}

// Valid reports whether k is KindPR or KindIssue.
func (k Kind) Valid() bool {
	return k == KindPR || k == KindIssue
}

// Noun names the kind in a sentence: "pull request" or "issue".
func (k Kind) Noun() string {
	if k == KindPR {
		return "pull request"
	}

	return "issue"
}

// Plural names the kind's items in a sentence: "pull requests" or "issues".
func (k Kind) Plural() string {
	return k.Noun() + "s"
}

// Ref names one pull request or issue. GitHub's numbers are shared by a repository's
// pull requests and issues, so the repository and number alone pick the item; Kind
// says which it is when the caller knows.
type Ref struct {
	Repo   repo.Name
	Number int
	Kind   Kind
}

// String writes the item as "owner/repo#number".
func (r Ref) String() string {
	return r.Repo.Ref(r.Number)
}

// Key is the item's case-folded "owner/repo#number", for comparing items and keying
// maps; the kind is left out, since the number alone picks the item.
func (r Ref) Key() string {
	return r.Repo.Key() + "#" + strconv.Itoa(r.Number)
}

// A repository's launch runs in a task's worktree rather than an item's: an upgrade's,
// deps-<YYYYMMDD>, or a fix of a security alert's, sec-<slug>-<YYYYMMDD>. The launcher names
// a task and the worktree maker checks it, each against these limits, so the two never
// drift apart.
const (
	// MaxTaskSlug is the longest slug a fix's task holds, in bytes.
	MaxTaskSlug = 24

	// MaxTaskBase is the longest task's base name: a fix's, its slug at MaxTaskSlug. The
	// worktree maker adds -2 up to -99 to a name that is taken.
	MaxTaskBase = len("sec-") + MaxTaskSlug + len("-YYYYMMDD")
)

// WorktreeName is the name of the worktree a session on an item runs in: "pr-<n>" for a
// pull request and "issue-<n>" for an issue. The same item always gets the same name, so
// launching it again finds its worktree. The coding agent gives a worktree started at a
// pull request's head the same "pr-<n>" name.
func WorktreeName(kind Kind, number int) string {
	return string(kind) + "-" + strconv.Itoa(number)
}

// ParseWorktreeName reads a name WorktreeName gives: the kind and a positive number of at
// most ten digits without a leading zero. ok is false for any other name.
func ParseWorktreeName(name string) (kind Kind, number int, ok bool) {
	prefix, digits, found := strings.Cut(name, "-")
	if !found || !Kind(prefix).Valid() || !validNumber(digits) {
		return "", 0, false
	}

	n, err := strconv.Atoi(digits)
	if err != nil {
		return "", 0, false
	}

	return Kind(prefix), n, true
}

// WorktreeBranchPrefix starts the name of the branch every worktree is made on, an item's
// or a task's: "worktree-<name>", as Claude Code names a worktree's branch too.
const WorktreeBranchPrefix = "worktree-"

// WorktreeBranch is the branch an item's worktree is made on: "worktree-pr-<n>" or
// "worktree-issue-<n>". A pull request opened from an issue's worktree, unless the agent
// switched branches, has that issue's.
func WorktreeBranch(kind Kind, number int) string {
	return WorktreeBranchPrefix + WorktreeName(kind, number)
}

// ParseWorktreeBranch reads a branch WorktreeBranch gives, as ParseWorktreeName reads its
// name. ok is false for any other branch, a task's among them.
func ParseWorktreeBranch(branch string) (kind Kind, number int, ok bool) {
	name, found := strings.CutPrefix(branch, WorktreeBranchPrefix)
	if !found {
		return "", 0, false
	}

	return ParseWorktreeName(name)
}

// validNumber reports whether s is a positive decimal of at most maxNumberDigits digits
// without a leading zero.
func validNumber(s string) bool {
	if s == "" || len(s) > maxNumberDigits || s[0] == '0' {
		return false
	}

	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}
