package agent_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mrz1836/nilbox/internal/agent"
)

func TestOfProcess(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]agent.ID{
		"claude": agent.Claude, "/opt/homebrew/bin/claude": agent.Claude, "2.1.319": agent.Claude,
		"codex": agent.Codex, "/usr/local/bin/codex": agent.Codex,
		"zsh": "", "node": "", "claude-helper": "", "2.1": "", "": "",
	} {
		got, ok := agent.OfProcess(command)
		assert.Equal(t, want, got.ID, command)
		assert.Equal(t, want != "", ok, command)
	}
}
