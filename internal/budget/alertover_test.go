package budget

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestAnAlertIsOverOnceItsBudgetRefills(t *testing.T) {
	t.Parallel()

	reset := time.Date(2026, 1, 10, 13, 0, 0, 0, time.UTC)
	key := alertFor(drainage{resource: "graphql", resetAt: reset}, time.UTC).Key

	assert.False(t, AlertOver(key, reset.Add(-time.Second)))
	assert.True(t, AlertOver(key, reset))
	assert.True(t, AlertOver(key, reset.Add(time.Hour)))

	for _, other := range []string{"", "update:1.2.3", "budget-draining-", "budget-draining-graphql-soon"} {
		assert.False(t, AlertOver(other, reset.Add(time.Hour)), "%q is no alert's key", other)
	}
}
