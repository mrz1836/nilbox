package claude_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/sessions"
	"github.com/mrz1836/nilbox/internal/sessions/observe/claude"
)

// wordsSession is the session the test transcript belongs to.
const wordsSession = "11111111-2222-4333-8444-555555555555"

func TestWordsReadsTheLastMessageInFull(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	project := filepath.Join(home, ".claude", "projects", "example-repo")
	require.NoError(t, os.MkdirAll(project, 0o700))

	require.NoError(t, os.WriteFile(filepath.Join(project, wordsSession+".jsonl"), fixture(t, "transcript.jsonl"), 0o600))

	words := claude.Words{Home: home}

	got, err := words.LastWords(t.Context(), sessions.Record{AgentSessionID: wordsSession})
	require.NoError(t, err)
	assert.Contains(t, got, "The change looks good.")

	_, err = words.LastWords(t.Context(), sessions.Record{AgentSessionID: "22222222-2222-4333-8444-555555555555"})
	require.ErrorIs(t, err, sessions.ErrNoWords, "no transcript")

	empty := filepath.Join(home, "other")
	require.NoError(t, os.MkdirAll(filepath.Join(empty, "projects", "p"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(empty, "projects", "p", wordsSession+".jsonl"), []byte("{}\n"), 0o600))

	_, err = words.LastWords(t.Context(), sessions.Record{AgentSessionID: wordsSession, ConfigDir: empty})
	require.ErrorIs(t, err, sessions.ErrNoWords, "a transcript with no message of the session's own")
}

func TestWordsReadsTheNewestMessageHoldingALine(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	project := filepath.Join(home, ".claude", "projects", "example-repo")
	require.NoError(t, os.MkdirAll(project, 0o700))

	message := func(text string, sidechain bool) string {
		body, err := json.Marshal(map[string]any{
			"type": "assistant", "isSidechain": sidechain,
			"message": map[string]any{"role": "assistant", "content": []map[string]string{{"type": "text", "text": text}}},
		})
		require.NoError(t, err)

		return string(body)
	}

	lines := []string{
		message("<!-- list -->\n- [ ] [U1] Bump it", false),
		message("<!-- list -->\n- [x] [U1] Bump it (abc1234)", false),
		message("<!-- list -->\n- [ ] [U1] a subagent's", true),
		message("Running the tests now.", false),
	}
	require.NoError(t, os.WriteFile(filepath.Join(project, wordsSession+".jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600))

	words := claude.Words{Home: home}
	r := sessions.Record{AgentSessionID: wordsSession}

	got, err := words.WordsHolding(t.Context(), r, "<!-- list -->")
	require.NoError(t, err)
	assert.Equal(t, "<!-- list -->\n- [x] [U1] Bump it (abc1234)", got, "the session's own newest holding it, not a subagent's")

	last, err := words.LastWords(t.Context(), r)
	require.NoError(t, err)
	assert.Equal(t, "Running the tests now.", last)

	_, err = words.WordsHolding(t.Context(), r, "<!-- other -->")
	require.ErrorIs(t, err, sessions.ErrNoWords)
}
