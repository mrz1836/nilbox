package repoguard_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The files that may name what makes a security advisory public: the client's one call for
// it, the service's one use of that call, and where the service declares, offers, and words
// the action.
const (
	advisoryClientFile = "internal/github/repoadvisories.go"
	advisoryActFile    = "internal/advisories/act.go"
	advisoryModelFile  = "internal/advisories/model.go"
	advisoryDecideFile = "internal/advisories/decide.go"
)

// TestOnlyTheAdvisoriesPublishAnAdvisory keeps publishing a security advisory, which can't be
// undone, to one path: the advisories' Act, which reads the advisory again, holds it to being
// merged, released, and named, and needs the user's own tick. No other package calls the
// client for it, and none names the action, so no routine, menu, or bulk action reaches it.
func TestOnlyTheAdvisoriesPublishAnAdvisory(t *testing.T) {
	t.Parallel()

	call := regexp.MustCompile(`\.PublishAdvisory\(`)
	action := regexp.MustCompile(`\bActionPublish\b`)

	act, ok := readText(t, advisoryActFile)
	require.True(t, ok, "%s is gone; update this guard", advisoryActFile)
	assert.Len(t, hits(advisoryActFile, act, call.MatchString), 1, "%s publishes in one place", advisoryActFile)

	assert.Empty(t, productionGoHits(t, call, advisoryActFile), "only the advisories publish one")
	assert.Empty(t, productionGoHits(t, action, advisoryActFile, advisoryModelFile, advisoryDecideFile),
		"only the advisories name publishing")
	assert.Empty(t, productionGoHits(t, regexp.MustCompile(`\bAdvisoryPublished\b`), advisoryClientFile),
		"only the client sends the state that publishes one")
}

// trashUsers are the files that move anything to the Trash: a tool's copy, and a private
// fork's clone, the one folder of the user's the app ever removes.
func trashUsers() []string {
	return []string{"internal/integrations/trash.go", "internal/core/adapters_forkclones.go"}
}

// TestOnlyAPrivateForksCloneIsEverRemoved keeps the app from removing any clone but one of a
// security advisory's private fork, which internal/forkclones takes only for one whose origin
// says so, on the user's click: nothing else moves a folder to the Trash, and nothing but the
// window calls Remove.
func TestOnlyAPrivateForksCloneIsEverRemoved(t *testing.T) {
	t.Parallel()

	for _, file := range trashUsers() {
		text, ok := readText(t, file)
		require.True(t, ok, "%s is gone; update this guard", file)
		assert.Len(t, hits(file, text, regexp.MustCompile(`\btrash\.Move\(`).MatchString), 1, file)
	}

	assert.Empty(t, productionGoHits(t, regexp.MustCompile(`\btrash\.Move\(`), trashUsers()...),
		"only these move anything to the Trash")
	assert.Empty(t, productionGoHits(t, regexp.MustCompile(`(?i)forkClones\)?\.Remove\(`)),
		"no sweep, setting, or routine removes a clone: only the window's click does")
}
