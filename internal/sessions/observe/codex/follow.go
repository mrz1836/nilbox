package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/mrz1836/nilbox/internal/fence"
	"github.com/mrz1836/nilbox/internal/paths"
	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/textutil"
)

// A thread's rollout file records each turn as it goes: task_started when one begins,
// task_complete or turn_aborted when it ends, the agent's messages, and an item_completed
// event for each command the agent ran, with its exit code. While the daemon cannot be
// reached, as it never can for a Codex home no daemon runs for (a profile's own, whose
// launches all passed config overrides), the observer follows each linked thread's rollout
// file from where it last read it, for what its latest turn shows: working or idle, the
// last message, and a command that changed GitHub. Nothing there says the session waits
// for the user, so its card says why it shows no more (OutsideServer).

// Bounds on following a rollout file: how much is read the first time (its end, which
// holds the latest turn's start unless that turn has written more since), how much at most
// on each poll, and the longest line weighed. A longer line (a command's long output) is
// passed over, which leaves a command that changed GitHub there to the read after the
// session stops working.
const (
	followFirstRead = 4 << 20
	followPerPoll   = 4 << 20
	followLine      = 1 << 20
	followBuffer    = 64 << 10
)

// Codex's words for a turn's events, as a rollout file writes them. Codex reads the turn_
// names as aliases of the task_ ones, so either may be written.
const (
	eventTurnStarted  = "task_started"
	eventTurnComplete = "task_complete"
	eventTurnAborted  = "turn_aborted"
	eventItemDone     = "item_completed"

	aliasTurnStarted  = "turn_started"
	aliasTurnComplete = "turn_complete"
)

// Interrupted is the detail of a session whose last turn was stopped before it finished.
const Interrupted = "The last turn was interrupted"

// rolloutFollow is how far one thread's rollout file was followed, and what its latest
// turn showed.
type rolloutFollow struct {
	// path is the thread's rollout file once found; looked is when it was last looked for
	// and not found.
	path   string
	looked time.Time

	// file is the file as last read, offset past the last whole line read, and midLine set
	// while the offset is inside a line (a first read that started inside the file, or a
	// line too long to weigh) whose rest is passed over. primed is set once a read reached
	// the file's end: the commands the first read finds ran before the session was
	// followed, and tell nothing.
	file    os.FileInfo
	offset  int64
	midLine bool
	primed  bool

	// state and detail are what the latest turn read shows, "" before one is; message is
	// the agent's latest; acted is set by a command that changed GitHub, until it is taken.
	state   sessions.State
	detail  string
	message string
	acted   bool
}

// locate finds the thread id's rollout file under root, a Codex home's sessions folder,
// once, and reports whether it has. A file not found is looked for again only every
// Recheck, since looking walks the folder.
func (f *rolloutFollow) locate(root, id string, now time.Time) bool {
	if f.path != "" {
		return true
	}

	if !f.looked.IsZero() && now.Sub(f.looked) < Recheck {
		return false
	}

	f.looked = now
	f.path = findRollout(root, id)

	return f.path != ""
}

// lost forgets the file after a read of it failed, so it is looked for again, no sooner
// than Recheck from now.
func (f *rolloutFollow) lost(now time.Time) {
	f.path, f.looked, f.file = "", now, nil
}

// takeActed reports whether a command changed GitHub since it was last asked, and forgets
// it.
func (f *rolloutFollow) takeActed() bool {
	acted := f.acted
	f.acted = false

	return acted
}

// follow reads what the rollout file holds past what was read of it, up to
// followPerPoll. A file read for the first time, another file, or one shorter than what
// was read is read anew from its last followFirstRead. Only a regular file is read
// (paths.OpenRegular), so a pipe put in its place never blocks the read.
func (f *rolloutFollow) follow() error {
	file, err := paths.OpenRegular(f.path)
	if err != nil {
		return fmt.Errorf("open the rollout file: %w", err)
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("read the rollout file: %w", err)
	}

	if f.file == nil || !os.SameFile(f.file, info) || info.Size() < f.offset {
		// A first read that starts inside the file starts inside a line.
		start := max(0, info.Size()-followFirstRead)
		*f = rolloutFollow{path: f.path, offset: start, midLine: start > 0}
	}

	f.file = info

	if f.offset < info.Size() {
		if _, err = file.Seek(f.offset, io.SeekStart); err != nil {
			return fmt.Errorf("read the rollout file: %w", err)
		}

		if err = f.scan(bufio.NewReaderSize(io.LimitReader(file, followPerPoll), followBuffer)); err != nil {
			return err
		}
	}

	f.primed = f.primed || f.offset >= info.Size()

	return nil
}

// scan weighs the whole lines in, moving the offset past each. It passes over the rest of
// a line it is inside of, and a line too long to weigh, and leaves a last line not yet
// ended for the next read, as Codex may be writing it, unless that is already too long to
// weigh: what of it was read is passed over, and its rest next time.
func (f *rolloutFollow) scan(in *bufio.Reader) error {
	for {
		line, n, long, err := readLine(in, followLine)

		switch {
		case errors.Is(err, io.EOF):
			if long || n >= followLine {
				f.offset += int64(n)
				f.midLine = true
			}

			return nil
		case err != nil:
			return fmt.Errorf("read the rollout file: %w", err)
		}

		f.offset += int64(n)

		if f.midLine || long {
			f.midLine = false

			continue
		}

		f.weigh(line)
	}
}

// readLine reads one line from in, up to and including its newline, returning it unless
// it runs over limit bytes, with how many bytes it read and whether it ran over. A line
// that runs over is read to its end all the same, so the next read starts after it.
func readLine(in *bufio.Reader, limit int) (line []byte, n int, long bool, err error) {
	var buf []byte

	for {
		chunk, readErr := in.ReadSlice('\n')
		n += len(chunk)

		if !long {
			if len(buf)+len(chunk) > limit {
				long, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}

		switch {
		case readErr == nil:
			return buf, n, long, nil
		case errors.Is(readErr, bufio.ErrBufferFull):
			continue
		default:
			return nil, n, long, readErr
		}
	}
}

// turnLine is one line of a rollout file, as far as following its turns needs it.
type turnLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type             string  `json:"type"`
		LastAgentMessage *string `json:"last_agent_message"`

		Item *struct {
			Type     string          `json:"type"`
			Command  json.RawMessage `json:"command"`
			Status   string          `json:"status"`
			ExitCode *int            `json:"exit_code"`
		} `json:"item"`
	} `json:"payload"`
}

// weigh notes what one line says: a turn that started or ended, a message from the agent,
// or a command that finished. Its bytes are checked before it is decoded, so most lines
// are never decoded.
func (f *rolloutFollow) weigh(line []byte) {
	if text := agentMessageOf(line); text != "" {
		f.message = text
	}

	if !mayTellTurn(line) {
		return
	}

	var l turnLine
	if json.Unmarshal(bytes.TrimSpace(line), &l) != nil || l.Type != "event_msg" {
		return
	}

	switch l.Payload.Type {
	case eventTurnStarted, aliasTurnStarted:
		f.state, f.detail = sessions.StateWorking, ""
	case eventTurnComplete, aliasTurnComplete:
		f.completed(l)
	case eventTurnAborted:
		f.state, f.detail = sessions.StateIdle, Interrupted
	case eventItemDone:
		f.weighCommand(l)
	}
}

// completed notes a turn that ended, and the last message it says the agent gave.
func (f *rolloutFollow) completed(l turnLine) {
	f.state, f.detail = sessions.StateIdle, ""

	if last := l.Payload.LastAgentMessage; last != nil && strings.TrimSpace(*last) != "" {
		f.message = strings.TrimSpace(*last)
	}
}

// weighCommand notes a finished command that changed GitHub, once a read reached the
// file's end before: the first read's commands ran before the session was followed.
func (f *rolloutFollow) weighCommand(l turnLine) {
	it := l.Payload.Item
	if !f.primed || it == nil || !strings.EqualFold(it.Type, itemCommand) || it.Status != commandCompleted ||
		it.ExitCode == nil || *it.ExitCode != 0 {
		return
	}

	if line := commandLineOf(it.Command); line != "" && fence.ChangesGitHub(line) {
		f.acted = true
	}
}

// commandLineOf returns the command a rollout recorded as one line: its words, as Codex
// ran them (a shell with -c and its line), each quoted, or the line itself where it
// recorded one.
func commandLineOf(raw json.RawMessage) string {
	var words []string
	if json.Unmarshal(raw, &words) == nil {
		quoted := make([]string, len(words))
		for i, w := range words {
			quoted[i] = textutil.ShellQuote(w)
		}

		return strings.Join(quoted, " ")
	}

	var line string
	if json.Unmarshal(raw, &line) == nil {
		return line
	}

	return ""
}

// mayTellTurn reports, from its bytes alone, whether line may be one of a turn's events
// or a finished command, which is all weigh decodes a line for.
func mayTellTurn(line []byte) bool {
	return slices.ContainsFunc([]string{
		eventTurnStarted, eventTurnComplete, eventTurnAborted, aliasTurnStarted, aliasTurnComplete, eventItemDone,
	}, func(event string) bool {
		return bytes.Contains(line, []byte(`"`+event+`"`))
	})
}

// agentMessageOf returns the text of a rollout line that is a message from the agent, or
// "", decoding only a line that may be one.
func agentMessageOf(line []byte) string {
	if !bytes.Contains(line, []byte(`"agent_message"`)) && !bytes.Contains(line, []byte(`"assistant"`)) {
		return ""
	}

	return agentText(line)
}
