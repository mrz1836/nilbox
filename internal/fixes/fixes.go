// Package fixes follows the fix passes the app launches. A fix pass is a launch of a fix
// prompt on a pull request (prompts.Prompt.FixPass), whose agent fixes what it finds on the
// pull request's own branch rather than asking its author to, and shows its list of issues
// as a GitHub task list under fixlist.Marker, ticking each once it is fixed. The package
// owns the fix_passes table.
//
// A pass is recorded when its launch starts (Service.Record, through the launcher's
// PassRecorder), under the ID the app minted for the launch's session, and followed through
// that session, then through each one that resumes it. The Follower reads the list from the
// agent's own files on this Mac, never from GitHub: the whole of a session's last message,
// only when the start of it the sessions' watcher keeps shows a list (fixlist.StartsList),
// and only when that start changed, the session stopped working, or a minute passed while it
// works. It works out on this Mac, from the folder the session runs in, whether the agent's
// commits are on the pull request's branch on GitHub: the head the inbox last read is the
// folder's head, or has it as an ancestor. The window reads the passes (Service.Recent) for
// the cards' counts and the review sheet's checklist.
//
// A pass tells its pull request's author on GitHub only when the user asked: at launch
// (TellAuto), or on a click (Service.TellAuthor). Telling is one comment as the pass starts,
// the user's reply saying they're reviewing the pull request, worded to hold whatever the
// review finds, then, once the agent starts fixing, the app's own section at the end of the
// description, a task list GitHub counts, which the app rewrites with the fixed issues
// ticked once the fixes are pushed and the session stops working. The user's own review ends
// it. The agent writes nothing on GitHub; the app does, through the GitHub the app gives it,
// which holds the inbox's footing for every write.
//
// The package reads the sessions, the inbox's pull requests, and the clone, and writes to
// GitHub, only through the interfaces it declares (Sessions, Pulls, Git, GitHub), which
// core adapts.
package fixes

import (
	"errors"
	"time"

	"github.com/mrz1836/nilbox/internal/fixlist"
	"github.com/mrz1836/nilbox/internal/repo"
)

// Following: how a pass is followed.
const (
	// ReadEvery is how often a session that works is read again while the start of its last
	// message, which is all the watcher keeps, shows a list that hasn't changed: the agent
	// may have ticked an issue past those first characters.
	ReadEvery = time.Minute

	// CloseAfter is how long a pass is followed once its session ended with no session
	// resuming it, so a resume still carries it on, and the push the agent made last is seen.
	CloseAfter = 24 * time.Hour

	// RecentWindow is how far back Recent reaches for passes the app no longer follows.
	RecentWindow = 7 * 24 * time.Hour

	// KeepClosed is how long a pass is kept once the app stopped following it, and
	// KeepPerItem how many of an item's closed passes are kept, the newest.
	KeepClosed  = 30 * 24 * time.Hour
	KeepPerItem = 20

	// RetryAfter is how long after a write to GitHub failed the app first tries it again on
	// its own, unless trying again won't change it (ErrRefused). Each failure in a row after
	// that doubles the wait, up to RetryAtMost, so a GitHub that keeps failing, as in an
	// outage, is asked a few times an hour rather than every minute.
	RetryAfter  = time.Minute
	RetryAtMost = 30 * time.Minute

	// WriteEvery is the least time between two writes of a pass's section.
	WriteEvery = time.Minute
)

var (
	// ErrNotFound is returned for a pass no launch recorded.
	ErrNotFound = errors.New("no such fix pass")

	// ErrNotTellable is returned for a click that tells the author of a pass that can't
	// tell them now (see Pass.CanTell).
	ErrNotTellable = errors.New("the fix pass can't tell its pull request's author now")

	// ErrRefused marks a telling that trying again won't change: the pull request is
	// closed or gone, the user may not edit its description, or the description would be
	// too long. The app tries it again only on the user's click.
	ErrRefused = errors.New("the telling was refused")

	// ErrClosed marks a refused telling (ErrRefused) that found its pull request merged,
	// closed, or gone: no one is left to tell, so the pass is over and closes, with no
	// problem to show.
	ErrClosed = errors.New("the pull request is no longer open")
)

// Tell is how a pass may tell its pull request's author on GitHub.
type Tell string

// How a pass may tell the author.
const (
	// TellAuto tells the author as the pass starts, and keeps the checklist once the agent
	// starts fixing: the user asked at launch.
	TellAuto Tell = "auto"

	// TellAsk tells the author only when the user clicks to.
	TellAsk Tell = "ask"

	// TellNever never tells: a pass that couldn't push, as one that only plans, or a pass on
	// a bot's pull request or the user's own.
	TellNever Tell = "never"
)

// Section is what the app knows of its section in a pull request's description.
type Section string

// What the app knows of its section.
const (
	// SectionNone is a section the app hasn't written yet.
	SectionNone Section = ""

	// SectionWritten is a section the app wrote, as the pass last wrote it.
	SectionWritten Section = "written"

	// SectionRemoved is a section the author took out of the description, and
	// SectionDamaged one whose markers no longer read as one section: the app writes no more.
	SectionRemoved Section = "removed"
	SectionDamaged Section = "damaged"
)

// NoticeState is what the app has told a pass's pull request's author.
type NoticeState string

// What the author has been told.
const (
	// NoticeNone is nothing yet.
	NoticeNone NoticeState = ""

	// NoticeTold is a pass whose comment is posted and whose section is in the description.
	NoticeTold NoticeState = "told"

	// NoticeStopped is a pass whose section the author removed, or whose markers are
	// damaged: the app writes no more.
	NoticeStopped NoticeState = "stopped"
)

// SectionWrite is what a telling does to the app's section of the description.
type SectionWrite string

// What a telling does to the section.
const (
	// SectionWriteNone leaves the description as it is.
	SectionWriteNone SectionWrite = ""

	// SectionWriteAdd adds the section after the author's text: the pass's first write.
	SectionWriteAdd SectionWrite = "add"

	// SectionWriteUpdate writes the section over the one the description holds.
	SectionWriteUpdate SectionWrite = "update"
)

// Started is a fix pass whose launch started, as the launcher records it. Every field is a
// plain value.
type Started struct {
	// SessionID is the ID the app minted for the launch's session.
	SessionID string

	// ItemID is the inbox's pull request, Repo its repository, and Number its number.
	ItemID int64
	Repo   repo.Name
	Number int

	// Head is the pull request's head commit the launch started at, or "" when it wasn't
	// known, and Dir the folder its session runs in: its worktree, or the clone.
	Head string
	Dir  string

	// Writes reports a session that may change files: its access doesn't only plan.
	Writes bool

	// Tell reports that the user asked at launch to tell the author on GitHub.
	Tell bool

	// Bot and Own report a pull request a bot opened, and one the user opened.
	Bot bool
	Own bool

	// At is when it started.
	At time.Time
}

// tell is how the pass may tell the author: never when it can't push, or the author is a
// bot or the user; at once when the user asked at launch; else on a click.
func (s Started) tell() Tell {
	switch {
	case !s.Writes || s.Bot || s.Own:
		return TellNever
	case s.Tell:
		return TellAuto
	default:
		return TellAsk
	}
}

// Pass is a fix pass as the window shows it. Every field is a plain value.
type Pass struct {
	// SessionID is the ID of the session its launch started, and FollowID the one it is
	// followed through now: the launch's, or the newest that resumed it.
	SessionID string `json:"sessionId"`
	FollowID  string `json:"followId"`

	// ItemID is the inbox's pull request, Repo its repository as owner/name, and Number its
	// number.
	ItemID int64  `json:"itemId"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`

	// Items are the issues the agent last listed, never nil; Fixed counts those ticked,
	// Total all of them, and ForAuthor those left for the author.
	Items     []fixlist.Item `json:"items"`
	Fixed     int            `json:"fixed"`
	Total     int            `json:"total"`
	ForAuthor int            `json:"forAuthor"`

	// Listed reports that the agent showed a list, and Nothing that it found nothing to fix.
	Listed  bool `json:"listed"`
	Nothing bool `json:"nothing"`

	// Verdict is the review the list recommends, from how the agent rated what it left for
	// the author (fixlist.List.Verdict).
	Verdict fixlist.Verdict `json:"verdict"`

	// Amendments are the lines the agent added to the description, some nested under the
	// line before, which the app writes in its section under the author's text, never nil.
	Amendments []fixlist.Amendment `json:"amendments"`

	// Pushed reports that every commit the agent made is on the pull request's branch on
	// GitHub, as the app last worked it out.
	Pushed bool `json:"pushed"`

	// Text is the list as markdown without its marker, for a person to paste into a review.
	Text string `json:"text"`

	// Tell is how the pass may tell the author, Notice what they have been told, and
	// CanTell reports that a click may tell them now: the first time, or again after a
	// write that failed (Service.TellAuthor).
	Tell    Tell   `json:"tell"`
	Notice  Notice `json:"notice"`
	CanTell bool   `json:"canTell"`

	// Click is what a click telling the author writes now, as TellAuthor would, so the
	// window's question before it says exactly that.
	Click Click `json:"click"`

	// Open reports a pass the app still follows.
	Open bool `json:"open"`

	// LaunchedAt is when it started, and EndedAt when its session last ended, or "", as RFC
	// 3339.
	LaunchedAt string `json:"launchedAt"`
	EndedAt    string `json:"endedAt"`
}

// Click is what a click telling a pass's author (Service.TellAuthor) writes on GitHub now.
type Click struct {
	// Comment reports that it posts the comment, filled in from the user's fix-started
	// reply, when they chose one.
	Comment bool `json:"comment"`

	// Section is what it does to the app's section of the description.
	Section SectionWrite `json:"section"`
}

// Notice is what the app has told a pass's pull request's author on GitHub.
type Notice struct {
	State NoticeState `json:"state"`

	// CommentURL is the comment the app posted, or "".
	CommentURL string `json:"commentUrl"`

	// InBody reports that the app's section is in the pull request's description.
	InBody bool `json:"inBody"`

	// Problem says why the last write failed, or "".
	Problem string `json:"problem"`
}

// Telling is one telling of a pass's pull request's author on GitHub.
type Telling struct {
	// Comment asks for the comment that tells the author the user is reviewing their pull
	// request, as the user's fix-started reply fills it in, before the section: none when
	// the user chose no such reply (Told.NoReply).
	Comment bool

	// Section is the app's section of the description, as fixlist.RenderSection makes it,
	// "" to leave the description alone. Append reports the pass's first write: a
	// description without a section gets it after the author's text, while a later write
	// that finds none finds the author removed it.
	Section string
	Append  bool
}

// Told is what a telling made happen on GitHub.
type Told struct {
	// CommentID and CommentURL are the comment GitHub posted, at CommentedAt; zero when
	// none was. NoReply reports a telling that asked for the comment and found no reply to
	// post it with: the user chose none, so the comment settles without one.
	CommentID   int64
	CommentURL  string
	CommentedAt time.Time
	NoReply     bool

	// Section is what became of the section: written, or found removed or damaged, which
	// writes nothing; SectionNone when the telling never reached it.
	Section Section
}
