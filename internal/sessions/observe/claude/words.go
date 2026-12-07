package claude

import (
	"context"
	"path/filepath"

	"github.com/mrz1836/nilbox/internal/sessions"
)

// Words reads a Claude Code session's last message in full from its transcript, for
// sessions.Service.LastWords, and its newest message holding a line, for
// sessions.WholeWordsHolding.
type Words struct {
	// Home is the user's home directory, whose .claude is the default config directory.
	Home string
}

// LastWords returns the last message the session r wrote, read from the end of its
// transcript under its config directory. It returns sessions.ErrNoWords when the
// transcript can't be found or holds no message of the session's own.
func (w Words) LastWords(_ context.Context, r sessions.Record) (string, error) {
	return w.newest(r, func(string) bool { return true })
}

// WordsHolding returns the newest message the session r wrote that holds line alone on a
// line of its own, read from the end of its transcript as LastWords reads the last one:
// an agent that shows a checklist and then says more is read for its checklist. It returns
// sessions.ErrNoWords when the transcript can't be found or its end holds no such message.
func (w Words) WordsHolding(_ context.Context, r sessions.Record, line string) (string, error) {
	return w.newest(r, func(text string) bool { return sessions.Holds(text, line) })
}

// newest returns the newest message of the session r's own, in the end of its transcript,
// that keep keeps, or sessions.ErrNoWords for none.
func (w Words) newest(r sessions.Record, keep func(string) bool) (string, error) {
	dir := r.ConfigDir
	if dir == "" {
		dir = filepath.Join(w.Home, agentInfo().ConfigDir)
	}

	path := findTranscript(dir, r.AgentSessionID)
	if path == "" {
		return "", sessions.ErrNoWords
	}

	text, err := lastMessageWhere(path, wordsTailBytes, keep)
	if err != nil {
		return "", err
	}

	if text == "" {
		return "", sessions.ErrNoWords
	}

	return text, nil
}
