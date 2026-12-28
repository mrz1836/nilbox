package core

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/advisories"
	"github.com/mrz1836/nilbox/internal/agent"
	"github.com/mrz1836/nilbox/internal/appdata"
	"github.com/mrz1836/nilbox/internal/autopilot"
	"github.com/mrz1836/nilbox/internal/autopilot/catalog"
	"github.com/mrz1836/nilbox/internal/autopilot/kit"
	"github.com/mrz1836/nilbox/internal/autopilot/spec"
	"github.com/mrz1836/nilbox/internal/autopilotprefs"
	"github.com/mrz1836/nilbox/internal/avatars"
	"github.com/mrz1836/nilbox/internal/backup"
	"github.com/mrz1836/nilbox/internal/branchrules"
	"github.com/mrz1836/nilbox/internal/clock"
	"github.com/mrz1836/nilbox/internal/describeit"
	"github.com/mrz1836/nilbox/internal/fixes"
	"github.com/mrz1836/nilbox/internal/forkclones"
	"github.com/mrz1836/nilbox/internal/ghthreads"
	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/hooks"
	"github.com/mrz1836/nilbox/internal/inbox"
	"github.com/mrz1836/nilbox/internal/integrationprefs"
	"github.com/mrz1836/nilbox/internal/item"
	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/launcher"
	"github.com/mrz1836/nilbox/internal/milestones"
	"github.com/mrz1836/nilbox/internal/notify"
	"github.com/mrz1836/nilbox/internal/notifyprefs"
	"github.com/mrz1836/nilbox/internal/people"
	prefsstore "github.com/mrz1836/nilbox/internal/prefs"
	"github.com/mrz1836/nilbox/internal/prompts"
	"github.com/mrz1836/nilbox/internal/release"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/reporules"
	"github.com/mrz1836/nilbox/internal/review"
	"github.com/mrz1836/nilbox/internal/scriptrun"
	"github.com/mrz1836/nilbox/internal/scripts"
	"github.com/mrz1836/nilbox/internal/secalerts"
	"github.com/mrz1836/nilbox/internal/sensitive"
	"github.com/mrz1836/nilbox/internal/settings"
	"github.com/mrz1836/nilbox/internal/setup"
	"github.com/mrz1836/nilbox/internal/snooze"
	"github.com/mrz1836/nilbox/internal/statusprefs"
	"github.com/mrz1836/nilbox/internal/testutil"
	"github.com/mrz1836/nilbox/internal/threadrules"
	"github.com/mrz1836/nilbox/internal/updateprefs"
	"github.com/mrz1836/nilbox/internal/worklog"
	"github.com/mrz1836/nilbox/internal/worktrees"
)

// boundOwner owns the repositories of the seeded items.
const boundOwner = "acme-org"

// boundRepo is the repository the core tests' clones and items belong to.
const boundRepo = "example-repo"

// boundFork is the private fork of a security advisory of boundRepo.
const boundFork = boundOwner + "/" + boundRepo + "-ghsa-2c3f-4g5h-6j7m"

// seededItems are the stored items the bound calls use: a pull request whose launch
// settings resolve, and an issue whose settings cannot, because its repository's launch
// defaults were edited by hand into flags the agent refuses.
type seededItems struct {
	item, stuck int64
}

// boundCall calls one bound method as the window does, on a core holding the seeded
// items, a notification, a worktree cleanup, and a clone with a linked worktree.
type boundCall func(ctx context.Context, c *Core, ids seededItems) (any, error)

// whileSecurityOff runs call, a Security call that would read GitHub, with the Security tab
// off, so it reads nothing from the network (secalerts' own tests read the alerts), and
// turns the switch on again for the calls after it.
func whileSecurityOff(ctx context.Context, c *Core, call func() (any, error)) (any, error) {
	if _, err := c.Settings.SetSecurityEnabled(ctx, false); err != nil {
		return nil, err
	}

	got, err := call()

	if _, onErr := c.Settings.SetSecurityEnabled(ctx, true); onErr != nil {
		return nil, onErr
	}

	return got, err
}

// securityLenses are the Security tab's view in each lens, through SetLens, the default
// one, by repository, kept after.
func securityLenses(ctx context.Context, c *Core) ([]secalerts.View, error) {
	byFix, err := c.Security.SetLens(ctx, secalerts.LensFix)
	if err != nil {
		return nil, err
	}

	byRepo, err := c.Security.SetLens(ctx, secalerts.LensRepo)

	return []secalerts.View{byFix, byRepo}, err
}

// securityTrends are the Security tab's trend with its switch off, its days none, never null,
// and on.
func securityTrends(ctx context.Context, c *Core) ([]any, error) {
	off, err := whileSecurityOff(ctx, c, func() (any, error) { return c.Security.Trend(ctx) })
	if err != nil {
		return nil, err
	}

	on, err := c.Security.Trend(ctx)

	return []any{off, on}, err
}

// boundUnitAlerts are the alerts of each fix on seedSecurity's repository's cards, in every
// list, as the repository lens lists them, and of a fix there is none of: each holding its
// lists, none null.
func boundUnitAlerts(ctx context.Context, c *Core) ([][]secalerts.UnitAlert, error) {
	read, err := c.Security.CardsIn(ctx, secalerts.LensRepo, "")
	if err != nil {
		return nil, err
	}

	name := boundOwner + "/" + boundRepo
	none, err := c.Security.UnitAlerts(ctx, name, secalerts.TabOpen, "dependabot:npm:left-pad:package.json")
	out := [][]secalerts.UnitAlert{none}

	for tab, sections := range map[secalerts.Tab][]secalerts.Section{
		secalerts.TabOpen: read.View.Shown.Open, secalerts.TabSnoozed: read.View.Shown.Snoozed,
		secalerts.TabDismissed: read.View.Shown.Dismissed,
	} {
		for _, key := range boundUnitKeys(sections) {
			alerts, unitErr := c.Security.UnitAlerts(ctx, name, tab, key)
			if unitErr != nil {
				return nil, unitErr
			}

			out = append(out, alerts)
		}
	}

	return out, err
}

// boundUnitKeys are the keys of the fixes on the repositories' cards of sections.
func boundUnitKeys(sections []secalerts.Section) []string {
	var out []string

	for _, s := range sections {
		for _, card := range s.Repos {
			for _, u := range card.Units {
				out = append(out, u.Key)
			}
		}
	}

	return out
}

// boundCalls are the bound methods whose results hold a list or a map, each by its
// service's type and its name. A list the window receives is [] and a map {}, never null,
// so the frontend reads them without a fallback.
func boundCalls(t *testing.T) map[string]boundCall {
	t.Helper()

	draft := prompts.Input{Name: "Triage", Nickname: "Triage", AppliesTo: prompts.AppliesToAny, Body: "Look at {{.URL}}"}
	defaults := launchdefaults.Input{Owner: boundOwner}

	calls := map[string]boundCall{
		"appinfo.Service.AgentVersions": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.AppInfo.AgentVersions(ctx), nil
		},
		"appinfo.Service.ToolVersions": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.AppInfo.ToolVersions(ctx), nil
		},
		"svcstatus.Service.Status": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.ServiceStatus.Status(ctx), nil
		},
		"svcstatus.Service.CheckNow": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// Off, so the check reads nothing from the network; svcstatus's own tests read
			// the pages.
			if _, err := c.Settings.SetRefreshInterval(ctx, settings.RefreshServiceStatus, 0); err != nil {
				return nil, err
			}

			return c.ServiceStatus.CheckNow(ctx), nil
		},
		"settings.Service.Get": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.Get(ctx)
		},
		"settings.Service.SetSecurityEnabled": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSecurityEnabled(ctx, true)
		},
		"settings.Service.SetSecuritySweepInterval": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSecuritySweepInterval(ctx, 3600)
		},
		"settings.Service.SetSecurityGenericSecrets": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSecurityGenericSecrets(ctx, true)
		},
		"secalerts.Service.Status": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Status(ctx)
		},
		"secalerts.Service.Cards": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Cards(ctx)
		},
		"secalerts.Service.CardsIfChanged": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.CardsIfChanged(ctx, "") // a window holding no view is sent it
		},
		"secalerts.Service.CardsIn": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			byFix, err := c.Security.CardsIn(ctx, secalerts.LensFix, "")
			if err != nil {
				return nil, err
			}

			byRepo, err := c.Security.CardsIn(ctx, secalerts.LensRepo, "")

			return []secalerts.CardsRead{byFix, byRepo}, err
		},
		"secalerts.Service.Related": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Related(ctx)
		},
		"secalerts.Service.Trend": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return securityTrends(ctx, c)
		},
		"secalerts.Service.CheckNow": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return whileSecurityOff(ctx, c, func() (any, error) { return c.Security.CheckNow(ctx) })
		},
		"secalerts.Service.Refresh": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return whileSecurityOff(ctx, c, func() (any, error) { return c.Security.Refresh(ctx, "code-scanning:CodeQL/go/a") })
		},
		"secalerts.Service.OpenAlert": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.OpenAlert(ctx, "dependabot:acme-org/example-repo#1")
		},
		"secalerts.Service.RepoFixPlan": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.RepoFixPlan(ctx, boundOwner+"/"+boundRepo)
		},
		"secalerts.Service.UnitAlerts": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return boundUnitAlerts(ctx, c)
		},
		"secalerts.Service.Snooze": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Snooze(ctx, []secalerts.Target{{Of: secalerts.TargetCard, Key: "code-scanning:CodeQL/go/a"}}, 3)
		},
		"secalerts.Service.Dismiss": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Dismiss(ctx, []secalerts.Target{{Of: secalerts.TargetAlert, Key: boundSecretAlert}})
		},
		"secalerts.Service.SetWarningsHidden": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.SetWarningsHidden(ctx, []string{}, true)
		},
		"secalerts.Service.SetSortOrder": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.SetSortOrder(ctx, secalerts.SortOrg)
		},
		"secalerts.Service.SetLens": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return securityLenses(ctx, c)
		},
		"secalerts.Service.Restore": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Security.Restore(ctx, []secalerts.Target{{Of: secalerts.TargetCard, Key: "dependabot:GHSA-aaaa-aaaa-aaaa"}})
		},
		"settings.Service.CollapsedSections": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.CollapsedSections(ctx)
		},
		"settings.Service.InboxOrder": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.InboxOrder(ctx)
		},
		"settings.Service.SetPinnedCollapsed": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPinnedCollapsed(ctx, true)
		},
		"settings.Service.SetPinnedSort": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPinnedSort(ctx, settings.PinnedSortPriority)
		},
		"settings.Service.SetPriorityBasis": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPriorityBasis(ctx, settings.PriorityLabels)
		},
		"settings.Service.SetListSort": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetListSort(ctx, settings.ListYours, settings.ListSortRepo)
		},
		"settings.Service.SetListKind": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetListKind(ctx, settings.ListYours, settings.ListKindIssues)
		},
		"settings.Service.SetStatusOrder": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetStatusOrder(ctx, nil)
		},
		"settings.Service.SetHiddenLabels": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetHiddenLabels(ctx, nil)
		},
		"settings.Service.SetCardAvatars": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCardAvatars(ctx, false)
		},
		"settings.Service.SetCardDensity": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCardDensity(ctx, settings.CardCompact)
		},
		"settings.Service.SetIgnoredWorkflows": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetIgnoredWorkflows(ctx, nil)
		},
		"settings.Service.SetMergeBotsOn": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetMergeBotsOn(ctx, true)
		},
		"settings.Service.SetMergeBots": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetMergeBots(ctx, nil)
		},
		"settings.Service.SetCardUnread": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCardUnread(ctx, false)
		},
		"settings.Service.SetCelebrations": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCelebrations(ctx, settings.CelebrationsQuiet)
		},
		"settings.Service.SetTerminal": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetTerminal(ctx, settings.TerminalApp)
		},
		"settings.Service.SetRunsTerminal": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetRunsTerminal(ctx, new(settings.TerminalApp))
		},
		"settings.Service.SetDefaultProfile": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetDefaultProfile(ctx, agent.Claude, settings.DefaultProfile)
		},
		"settings.Service.SetBranchRules": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetBranchRules(ctx, branchrules.Defaults())
		},
		"settings.Service.SetRepoRule": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetRepoRule(ctx, "acme-org", reporules.RuleMuted)
		},
		"settings.Service.SetDefaultAgent": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetDefaultAgent(ctx, agent.Codex)
		},
		"settings.Service.SetWatchPushes": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetWatchPushes(ctx, false)
		},
		"settings.Service.SetFollowSessions": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetFollowSessions(ctx, false)
		},
		"settings.Service.SetCodexEffort": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCodexEffort(ctx, true)
		},
		"settings.Service.SetCodexFast": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCodexFast(ctx, true)
		},
		"settings.Service.SetClaudeAPIKey": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetClaudeAPIKey(ctx, true)
		},
		"settings.Service.SetCodexAPIKey": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCodexAPIKey(ctx, true)
		},
		"sessions.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Sessions.List(ctx)
		},
		"endedtogether.Service.EndedTogether": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.EndedTogether.EndedTogether(ctx)
		},
		"endedtogether.Service.ResumeMany": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// A session the ledger doesn't hold opens no terminal, and fails in words.
			got, err := c.EndedTogether.ResumeMany(ctx, []string{"0f8c1e2a-5b4d-4c3e-9a1f-2b3c4d5e6f71"})
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, launcher.ResumeFailed, got[0].State)

			return got, nil
		},
		"fixes.Service.Recent": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			// A pass that listed nothing yet, so its items are the empty list a pass starts with.
			err := fixes.Record(ctx, c.Fixes, fixes.Started{
				SessionID: "0f8c1e2a-5b4d-4c3e-9a1f-2b3c4d5e6f70", ItemID: ids.item,
				Repo: repo.Name{Owner: boundOwner, Repo: ghRepo}, Number: 7, Writes: true,
			})
			if err != nil {
				return nil, err
			}

			return c.Fixes.Recent(ctx)
		},
		"profiles.Service.Agents": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Profiles.Agents(ctx)
		},
		"settings.Service.SetWorktreeDefault": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetWorktreeDefault(ctx, false)
		},
		"settings.Service.SetWorktreeAutoCleanup": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetWorktreeAutoCleanup(ctx, false)
		},
		"settings.Service.SetPaneAddsClones": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPaneAddsClones(ctx, false)
		},
		"settings.Service.SetPaneShowsItem": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPaneShowsItem(ctx, true)
		},
		"settings.Service.SetWorktreeReviewCleanup": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetWorktreeReviewCleanup(ctx, false)
		},
		"settings.Service.SetPullAfterMerge": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetPullAfterMerge(ctx, false)
		},
		"settings.Service.SetCloneRoot": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetCloneRoot(ctx, "~/projects")
		},
		"settings.Service.AddCloneLocations": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.AddCloneLocations(ctx, []string{"~/work"})
		},
		"settings.Service.RemoveCloneLocation": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.RemoveCloneLocation(ctx, "~/elsewhere")
		},
		"settings.Service.PreviewCloneLocation": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.PreviewCloneLocation(ctx, "~/src")
		},
		"settings.Service.CheckCloneLocations": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.CheckCloneLocations(ctx)
		},
		"settings.Service.SuggestCloneRoots": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SuggestCloneRoots(ctx)
		},
		"settings.Service.CreateCloneRoot": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.CreateCloneRoot(ctx, "~/code")
		},
		"settings.Service.SetTrustedBots": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetTrustedBots(ctx, nil)
		},
		"settings.Service.ResetTrustedBots": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.ResetTrustedBots(ctx)
		},
		"settings.Service.SetSnoozeDays": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSnoozeDays(ctx, 5)
		},
		"settings.Service.SetSnoozeWake": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSnoozeWake(ctx, snooze.DefaultRules())
		},
		"settings.Service.SetSensitiveScope": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSensitiveScope(ctx, sensitive.ScopeOutside)
		},
		"settings.Service.SetSensitiveCategory": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSensitiveCategory(ctx, sensitive.CategoryReview, true)
		},
		"settings.Service.SetSensitivePatterns": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSensitivePatterns(ctx, nil)
		},
		"settings.Service.SetMenuBar": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetMenuBar(ctx, true)
		},
		"settings.Service.SetNotificationBanner": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetNotificationBanner(ctx, notifyprefs.KindWoke, true)
		},
		"settings.Service.SetProjectsTipDismissed": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetProjectsTipDismissed(ctx, true)
		},
		"settings.Service.SetReviewTab": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetReviewTab(ctx, settings.ReviewTabComments)
		},
		"settings.Service.SetNotificationsTab": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetNotificationsTab(ctx, settings.NotificationsTabGitHub)
		},
		"settings.Service.SetConversationOrder": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetConversationOrder(ctx, settings.ConversationNewest)
		},
		"settings.Service.SetGitHubNotificationSwitch": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetGitHubNotificationSwitch(ctx, threadrules.SwitchAuto, true)
		},
		"settings.Service.SetGitHubNotificationTrigger": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetGitHubNotificationTrigger(ctx, threadrules.TriggerReviewed, false)
		},
		"settings.Service.SetStatusProvider": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetStatusProvider(ctx, statusprefs.ProviderOpenAI, false)
		},
		"settings.Service.SetStatusPart": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetStatusPart(ctx, "claude.ai", true)
		},
		"settings.Service.SetGitHubNotificationAction": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetGitHubNotificationAction(ctx, threadrules.ActionRead)
		},
		"settings.Service.SetSectionCollapsed": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetSectionCollapsed(ctx, settings.ListYours, false)
		},
		"settings.Service.SetTheme": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetTheme(ctx, settings.ThemeDark)
		},
		"settings.Service.SetTextSize": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetTextSize(ctx, settings.TextSizeLarge)
		},
		"settings.Service.SetToastSeconds": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetToastSeconds(ctx, 20)
		},
		"settings.Service.SetUpdateMode": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetUpdateMode(ctx, updateprefs.ModeNotify)
		},
		"settings.Service.SetWindowSize": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetWindowSize(ctx, settings.DefaultWindowSize())
		},
		"profiles.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Profiles.List(ctx)
		},
		"profiles.Service.Rediscover": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Profiles.Rediscover(ctx)
		},
		// The fake runner runs no gh, so the sign-in reads as no GitHub CLI, or as signed
		// out where gh is installed, and never as ready.
		"setup.Service.GitHub": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Setup.GitHub(ctx)
			assert.Contains(t, []setup.GitHubState{setup.GitHubNoCLI, setup.GitHubSignedOut}, got.State)

			return got, err
		},
		"setup.Service.Terminals": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Setup.Terminals(ctx), nil
		},
		// A found nil unlocks nothing, so its list is the one that starts empty.
		"milestones.Service.Reached": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Milestones.Reached(ctx, milestones.Reach{Loud: true})
		},
		"prompts.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.List(ctx)
		},
		"prompts.Service.Create": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Create(ctx, draft)
		},
		"prompts.Service.Update": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Update(ctx, firstPrompt(ctx, t, c).ID, firstInput(ctx, t, c))
		},
		"prompts.Service.Duplicate": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Duplicate(ctx, firstPrompt(ctx, t, c).ID)
		},
		"prompts.Service.Reset": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Reset(ctx, firstPrompt(ctx, t, c).ID)
		},
		"prompts.Service.Check": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Prompts.Check(ctx, prompts.CheckRequest{Input: draft, ItemID: ids.item})
		},
		"prompts.Service.Variables": func(_ context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Variables(), nil
		},
		"prompts.Service.Backups": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.Backups(ctx)
		},
		"prompts.Service.PreviewImport": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			path := filepath.Join(t.TempDir(), "prompts.json")
			if _, err := c.Prompts.Export(ctx, path, nil); err != nil {
				return nil, err
			}

			return c.Prompts.PreviewImport(ctx, prompts.ImportSource{Kind: prompts.SourceFile, Path: path})
		},
		"backup.Service.Export": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Backup.Export(ctx, filepath.Join(t.TempDir(), "backup.json"), backup.Sections())
		},
		"backup.Service.Preview": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return previewBackup(ctx, t, c)
		},
		"backup.Service.Import": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			p, err := previewBackup(ctx, t, c)
			if err != nil {
				return nil, err
			}

			return c.Backup.Import(ctx, backup.Request{
				Path: p.Path, Hash: p.Hash, Sections: backup.Sections(), Mode: backup.ModeMerge,
			})
		},
		"launchdefaults.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.LaunchDefaults.List(ctx)
		},
		"launchdefaults.Service.Check": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.LaunchDefaults.Check(ctx, defaults)
		},
		"launchdefaults.Service.Save": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.LaunchDefaults.Save(ctx, defaults)
		},
		"launchdefaults.Service.Targets": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.LaunchDefaults.Targets(ctx)
		},
		"inbox.Service.Snapshot": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Inbox.Snapshot(ctx)
		},
		"inbox.Service.ItemsByID": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			// No refresh has signed an account in, so none of the seeded items is shown.
			return c.Inbox.ItemsByID(ctx, []int64{ids.item, ids.stuck})
		},
		"inbox.Service.Pin": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Inbox.Pin(ctx, ids.item)
		},
		"inbox.Service.Unpin": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Inbox.Unpin(ctx, ids.item)
		},
		"inbox.Service.Snooze": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Inbox.Snooze(ctx, ids.item, 1)
		},
		"people.Contacts.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Contacts.List(ctx)
		},
		"people.Contacts.Save": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Contacts.Save(ctx, people.Contact{Login: "octo-other", Slack: "octo"})
		},
		"people.Contacts.Delete": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Contacts.Delete(ctx, "octo-other")
		},
		"inbox.Service.Dismiss": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Inbox.Dismiss(ctx, ids.item)
		},
		"inbox.Service.Restore": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Inbox.Restore(ctx, ids.item)
		},
		"launcher.Service.Resolve": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Launcher.Resolve(ctx, launcher.LaunchRequest{ItemID: ids.item})
		},
		"launcher.Service.ResolveItems": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Launcher.ResolveItems(ctx, []int64{ids.item, ids.stuck, ids.stuck + 100})
			require.NoError(t, err)
			require.Len(t, got, 2, "an item no longer stored is left out")
			require.NotEmpty(t, got[0].Problem+got[1].Problem, "one item cannot resolve")

			return got, nil
		},
		"launcher.Service.ResolveRepos": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			all, err := c.Prompts.List(ctx)
			require.NoError(t, err)

			i := slices.IndexFunc(all, func(p prompts.Prompt) bool { return p.AppliesTo == prompts.AppliesToRepo })
			require.GreaterOrEqual(t, i, 0, "a prompt for repositories is seeded")

			got, err := c.Launcher.ResolveRepos(ctx, launcher.RepoTargetsRequest{
				Repos:    []string{boundOwner + "/" + boundRepo, boundOwner + "/pinned-repo", "not a name"},
				PromptID: all[i].ID,
			})
			require.NoError(t, err)
			require.Len(t, got, 3)
			require.NotNil(t, got[1].Resolution, "a repository with no clone still resolves")
			require.NotEmpty(t, got[2].Problem, "a name that isn't one says so on its own target")

			return got, nil
		},
		"worktrees.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Worktrees.List(ctx)
			require.NoError(t, err)
			require.Len(t, got.Repos, 1)
			require.Len(t, got.Repos[0].Worktrees, 2, "the main worktree and the linked one")

			return got, nil
		},
		"worktrees.Service.Details": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			snap, err := c.Worktrees.List(ctx)
			require.NoError(t, err)
			require.Len(t, snap.Repos, 1)
			require.Len(t, snap.Repos[0].Worktrees, 2, "the main worktree and the linked one")

			got, err := c.Worktrees.Details(ctx, snap.Repos[0].Path, snap.Repos[0].Worktrees[1].Path)
			require.NotEmpty(t, got.Errors, "git refuses the status here, which Details says rather than fails")

			return got, err
		},
		"worktrees.Service.RecentCleanups": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Worktrees.RecentCleanups(ctx)
			require.NotEmpty(t, got)

			return got, err
		},
		"worktrees.Service.RemoveAllClean": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Worktrees.RemoveAllClean(ctx, nil)
		},
		"worktrees.Service.CleanUpFinished": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Worktrees.CleanUpFinished(ctx, nil)
		},
		"worktrees.Service.DeleteBranches": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Worktrees.DeleteBranches(ctx, nil)
		},
		"worktrees.Service.Sweep": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Worktrees.Sweep(ctx), nil
		},
		"worktrees.Service.LastSweep": func(_ context.Context, c *Core, _ seededItems) (any, error) {
			return c.Worktrees.LastSweep(), nil
		},
		"settings.Service.SetMergeMethod": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetMergeMethod(ctx, settings.MergeMethodSquash)
		},
		"settings.Service.SetBypassOwn": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetBypassOwn(ctx, true)
		},
		"settings.Service.SetNudgeAfterHours": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetNudgeAfterHours(ctx, 48)
		},
		"settings.Service.SetNudgeSnooze": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetNudgeSnooze(ctx, true)
		},
		"settings.Service.SetFixTellAuthor": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetFixTellAuthor(ctx, false)
		},
		"settings.Service.SetConfirmPosts": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetConfirmPosts(ctx, false)
		},
		"settings.Service.SetIntegrationEnabled": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetIntegrationEnabled(ctx, integrationprefs.MageX, integrationprefs.SwitchOff)
		},
		"settings.Service.SetIntegrationPath": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetIntegrationPath(ctx, integrationprefs.MageX, "")
		},
		"settings.Service.SetRunsIn": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetRunsIn(ctx, integrationprefs.RunsInTerminal)
		},
		"settings.Service.SetOfferAfterMerge": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetOfferAfterMerge(ctx, false)
		},
		"scriptrun.Service.Runs": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.ScriptRuns.Runs(ctx, scriptrun.Filter{})
			require.Len(t, got, 4)

			return got, err
		},
		"settings.Service.SetScriptSources": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetScriptSources(ctx, true, true)
		},
		"settings.Service.SetIntegrationsAnnounced": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetIntegrationsAnnounced(ctx, true)
		},
		"settings.Service.HideToolUpdate": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.HideToolUpdate(ctx, integrationprefs.MageX, "1.33.0")
		},
		"settings.Service.SetScriptsLastPage": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetScriptsLastPage(ctx, integrationprefs.PageHooks)
		},
		"settings.Service.SetScriptsLastRepo": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetScriptsLastRepo(ctx, "~/projects/example-repo")
		},
		"settings.Service.SetScriptsSectionOpen": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetScriptsSectionOpen(ctx, integrationprefs.SectionHooksReady, false)
		},
		"settings.Service.SetShowRuns": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetShowRuns(ctx, true)
		},
		"settings.Service.SetReleaseSort": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetReleaseSort(ctx, integrationprefs.ReleaseSortName)
		},
		"settings.Service.SetDepsSort": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetDepsSort(ctx, integrationprefs.DepsSortName)
		},
		"settings.Service.SetRefreshInterval": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Settings.SetRefreshInterval(ctx, settings.RefreshChecks, 30)
		},
		"scripts.Service.Repos": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Scripts.Repos(ctx)
			require.Len(t, got, 1)

			return got, err
		},
		"scripts.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			off, err := c.Scripts.List(ctx, "~/projects/example-repo", false)
			require.NoError(t, err)
			require.True(t, off.Off, "automatic, with neither tool found")
			require.NotNil(t, off.Sections)

			_, err = c.Settings.SetIntegrationEnabled(ctx, integrationprefs.Scripts, integrationprefs.SwitchOn)
			require.NoError(t, err)

			_, err = c.Scripts.Save(ctx, scripts.UserScript{
				Name: "Fix all", Command: "magex format:fix", Icon: scripts.IconPlay, Scope: scripts.ScopeAll,
			})
			require.NoError(t, err)

			got, err := c.Scripts.List(ctx, "~/projects/example-repo", true)
			require.Len(t, got.Sections, 4)
			require.NotEmpty(t, got.Sections[0].Entries, "the user's own script, with its repositories")
			require.Len(t, got.Sections[1].Entries, 1, "the clone's t3.json")

			return got, err
		},
		"scripts.Service.Save": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Scripts.Save(ctx, scripts.UserScript{
				Name: "Test", Command: "magex test", Icon: scripts.IconTest, Scope: scripts.ScopeGo,
			})
		},
		"scripts.Service.Duplicate": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			saved, err := c.Scripts.Save(ctx, scripts.UserScript{
				Name: "Deploy", Command: "magex deploy", Icon: scripts.IconBuild, Scope: scripts.ScopeRepos,
				Repos: []string{"acme-org/example-repo"},
			})
			require.NoError(t, err)

			return c.Scripts.Duplicate(ctx, saved.ID)
		},
		"scripts.Service.RepoNames": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Scripts.RepoNames(ctx)
			require.Empty(t, got, "the fake git reads no origin")

			return got, err
		},
		"hooks.Service.Repos": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Hooks.Repos(ctx, false)
			require.Len(t, got.Repos, 1, "the clone with a config, which the fake git can't read")

			return got, err
		},
		"manifests.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Manifests.List(ctx, false)
			require.Empty(t, got.Clones, "the fake git reads no origin, so no clone is on GitHub")

			return got, err
		},
		"manifests.Service.MarkChecked": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Manifests.MarkChecked(ctx, "acme-org/example-repo")
		},
		"manifests.Service.ClearChecked": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Manifests.ClearChecked(ctx, "acme-org/example-repo")
		},
		"hooks.Service.ActionResult": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Hooks.ActionResult(ctx, 3)
			require.Equal(t, hooks.OutcomeInstalled, got.Outcome)

			return got, err
		},
		"hooks.Service.ChecksResult": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Hooks.ChecksResult(ctx, 4)
			require.Equal(t, hooks.ScopeAll, got.Scope)

			return got, err
		},
		"release.Service.ReleaseResult": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Release.ReleaseResult(ctx, 2)
			require.Equal(t, release.ResultNotPushed, got.Kind)

			return got, err
		},
		"scriptrun.Service.Run": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.ScriptRuns.Run(ctx, 1)
		},
		"integrations.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Integrations.List(ctx)
			require.Len(t, got.Tools, 2)

			return got, err
		},
		"review.Service.Open": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Review.Open(ctx, ids.item)
			require.NotEmpty(t, got.Files)
			require.NotEmpty(t, got.Timeline.Items)

			return got, err
		},
		"review.Service.Rebuild": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Review.Rebuild(ctx, ids.item)
			require.NotEmpty(t, got.Files)
			require.NotEmpty(t, got.Timeline.Items)

			return got, err
		},
		"advisories.Service.Open": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Advisories.Open(ctx, boundFork)
		},
		"advisories.Service.Unfinished": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			fork, err := repo.Parse(boundFork)
			require.NoError(t, err)

			advisories.RecordMerged(ctx, c.Advisories, map[repo.Name]time.Time{fork: time.Now()})

			got, err := c.Advisories.Unfinished(ctx)
			require.NotEmpty(t, got)

			return got, err
		},
		"forkclones.Service.Found": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.ForkClones.Found(ctx)
		},
		"forkclones.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.ForkClones.List(ctx)
		},
		"forkclones.Service.Remove": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.ForkClones.Remove(ctx, []forkclones.Pick{{Path: "/nowhere"}})
			require.NotEmpty(t, got)

			return got, err
		},
		"issues.Service.Open": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Issues.Open(ctx, ids.stuck)
			require.NotEmpty(t, got.Timeline.Items)

			return got, err
		},
		"review.Service.Patches": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Review.Patches(ctx, ids.item, "abc123", []string{"login.go"})
			require.NotEmpty(t, got)

			return got, err
		},
		"issues.Service.Replies": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Issues.Replies(ctx)
		},
		"issues.Service.Avatars": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// No logins asks nothing of the avatar host.
			return c.Issues.Avatars(ctx, nil)
		},
		"avatars.Service.Pictures": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// No logins asks nothing of the avatar host.
			return c.Avatars.Pictures(ctx, nil)
		},
		"avatars.Service.PicturesFor": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// No people and a bot with no URL ask nothing of the avatar host.
			return c.Avatars.PicturesFor(ctx, nil, []avatars.Bot{{Login: "dependabot"}})
		},
		"review.Service.ReviewerCandidates": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			// The directory knows no one yet, so the lists are empty, never null.
			return c.Review.ReviewerCandidates(ctx, ids.item)
		},
		"review.Service.AssigneeCandidates": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			got, err := c.Review.AssigneeCandidates(ctx, ids.item)
			require.NotEmpty(t, got.People, "the user, at least")

			return got, err
		},
		"review.Service.SearchAssignees": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			// No words search nothing on GitHub.
			return c.Review.SearchAssignees(ctx, ids.item, "")
		},
		"issues.Service.AssigneeCandidates": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Issues.AssigneeCandidates(ctx, ids.stuck)
		},
		"issues.Service.SearchAssignees": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Issues.SearchAssignees(ctx, ids.stuck, "  ")
		},
		"review.Service.Replies": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Review.Replies(ctx, review.ReplyApprove)
			require.NotEmpty(t, got.Replies)

			return got, err
		},
		"ghthreads.Service.Snapshot": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.GHThreads.Snapshot(ctx)
			require.Len(t, got.Newest, 1, "the pull request's notification")

			return got, err
		},
		"ghthreads.Service.CheckNow": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// The fake runner lends no token, so the pass asks GitHub nothing and says why.
			got, err := c.GHThreads.CheckNow(ctx)
			require.NotEmpty(t, got.Status.LastError)
			require.Len(t, got.Newest, 1, "what the last pass read stays")

			return got, err
		},
		// Keep first queues the notification by hand, so the lists of both the queue and the
		// ledger have an element.
		"ghthreads.Service.Keep": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			n, err := c.GHThreads.ClearItemThreads(ctx, boundOwner, boundRepo, 7)
			require.NoError(t, err)
			require.Equal(t, 1, n, "queued by hand, with no Syncer to send it")

			queued, err := c.GHThreads.Snapshot(ctx)
			require.NoError(t, err)
			require.Len(t, queued.Queued, 1)

			got, err := c.GHThreads.Keep(ctx, []int64{queued.Queued[0].ID})
			require.Len(t, got.Recent, 1, "kept")

			return got, err
		},
		"ghthreads.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.GHThreads.List(ctx)
			require.Len(t, got.Threads, 1, "the pull request's notification")

			return got, err
		},
		// The fake runner lends no token, so a mark of a thread the mirror doesn't list, which
		// borrows none, answers with the Snapshot as it stands.
		"ghthreads.Service.MarkDone": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.GHThreads.MarkDone(ctx, []int64{1})
			require.Len(t, got.Newest, 1, "nothing marked")

			return got, err
		},
		"ghthreads.Service.MarkRead": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.GHThreads.MarkRead(ctx, []int64{1})
			require.Len(t, got.Newest, 1, "nothing marked")

			return got, err
		},
		// With no Syncer to run it, a bulk mark started stays running, marking nothing. Each
		// call stops the one an earlier call left running first: they share the Core.
		"ghthreads.Service.StartBulkDone": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			_, err := c.GHThreads.StopBulkDone(ctx)
			require.NoError(t, err)

			got, err := c.GHThreads.StartBulkDone(ctx, ghthreads.BulkDoneRequest{
				Age: ghthreads.BulkAgeAny, Repos: []string{boundOwner + "/" + boundRepo},
			})
			require.True(t, got.BulkDone.Running)
			require.Len(t, got.BulkDone.Repos, 1)

			return got, err
		},
		"ghthreads.Service.StopBulkDone": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			_, err := c.GHThreads.StopBulkDone(ctx)
			require.NoError(t, err)

			_, err = c.GHThreads.StartBulkDone(ctx, ghthreads.BulkDoneRequest{Age: ghthreads.BulkAgeWeek, All: true})
			require.NoError(t, err)

			got, err := c.GHThreads.StopBulkDone(ctx)
			require.True(t, got.BulkDone.Stopped)

			return got, err
		},
		"ghthreads.Service.DismissBulkDone": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			_, err := c.GHThreads.StopBulkDone(ctx)
			require.NoError(t, err)

			got, err := c.GHThreads.DismissBulkDone(ctx)
			require.Empty(t, got.BulkDone.StartedAt, "nothing left to show")

			return got, err
		},
		"notify.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			got, err := c.Notifications.List(ctx)
			require.Len(t, got.Items, 3, "an item's notification, one about no item, and one about a run")
			assert.Equal(t, int64(1), got.Items[0].RunID, "the run a click opens")

			return got, err
		},
	}

	maps.Copy(calls, autopilotBoundCalls(t))

	return calls
}

// autopilotBoundCalls are the bound calls of Autopilot's service and settings, each over a
// routine of its own.
func autopilotBoundCalls(t *testing.T) map[string]boundCall {
	t.Helper()

	setting := func(set func(ctx context.Context, s *settings.Service) (settings.Settings, error)) boundCall {
		return func(ctx context.Context, c *Core, _ seededItems) (any, error) { return set(ctx, c.Settings) }
	}

	return map[string]boundCall{
		"settings.Service.SetAutopilotEnabled": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotEnabled(ctx, true)
		}),
		"settings.Service.SetAutopilotPaused": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotPaused(ctx, true)
		}),
		"settings.Service.SetAutopilotDefaultMode": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotDefaultMode(ctx, autopilotprefs.ModeDryRun)
		}),
		"settings.Service.SetAutopilotAgentsAtOnce": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotAgentsAtOnce(ctx, 1)
		}),
		"settings.Service.SetAutopilotRunsPerDay": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotRunsPerDay(ctx, 10)
		}),
		"settings.Service.SetAutopilotActionsPerDay": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotActionsPerDay(ctx, 10)
		}),
		"settings.Service.SetAutopilotActionsPerHour": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotActionsPerHour(ctx, 200)
		}),
		"settings.Service.SetAutopilotDailyCap": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotDailyCap(ctx, autopilotprefs.DailyCap{Amount: 25, Unit: autopilotprefs.UnitUSD})
		}),
		"settings.Service.SetAutopilotKeepAwake": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotKeepAwake(ctx, true)
		}),
		"settings.Service.SetAutopilotHoldOnOutage": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotHoldOnOutage(ctx, false)
		}),
		"settings.Service.SetAutopilotMergePastRules": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotMergePastRules(ctx, true)
		}),
		"settings.Service.SetAutopilotCatchUpHours": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotCatchUpHours(ctx, 12)
		}),
		"settings.Service.SetAutopilotHistoryDays": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotHistoryDays(ctx, 60)
		}),
		"settings.Service.SetAutopilotLogDays": setting(func(ctx context.Context, s *settings.Service) (settings.Settings, error) {
			return s.SetAutopilotLogDays(ctx, 14)
		}),
		"autopilot.Service.Catalog": func(context.Context, *Core, seededItems) (any, error) {
			return (&autopilot.Service{}).Catalog(), nil
		},
		"describeit.Service.Conversation": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.DescribeIt.Conversation(ctx)
		},
		"describeit.Service.NewConversation": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.DescribeIt.NewConversation(ctx, describeit.AgentChoice{})
		},
		"describeit.Service.Proposals": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			cards, err := c.DescribeIt.Proposals(ctx)
			require.Len(t, cards, 1, "the seeded proposal from the user's own Claude Code, every list of its card")

			return cards, err
		},
		"describeit.Service.Plugins": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// Each of Claude Code's profiles, saying why its state can't be read here.
			return c.DescribeIt.Plugins(ctx)
		},
		"autopilot.Service.List": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			boundRoutine(ctx, t, c, "Bound list")

			return c.Autopilot.List(ctx)
		},
		"autopilot.Service.Get": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Get(ctx, boundRoutine(ctx, t, c, "Bound get").ID)
		},
		"autopilot.Service.Save": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Save(ctx, autopilot.Draft{Name: "Bound save", Spec: boundSpec()})
		},
		"autopilot.Service.Duplicate": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Duplicate(ctx, boundRoutine(ctx, t, c, "Bound duplicate").ID)
		},
		"autopilot.Service.SetEnabled": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.SetEnabled(ctx, boundRoutine(ctx, t, c, "Bound switch").ID, true, autopilot.CurrentRun)
		},
		"autopilot.Service.SetMode": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.SetMode(ctx, boundRoutine(ctx, t, c, "Bound mode").ID, autopilotprefs.ModeDryRun, autopilot.CurrentRun)
		},
		"autopilot.Service.Suggest": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Suggest(ctx)
		},
		"autopilot.Service.Watching": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Watching(ctx, boundRoutine(ctx, t, c, "Bound watching").ID)
		},
		"autopilot.Service.Describe": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Describe(ctx, autopilot.Draft{Name: "Bound describe", Spec: boundSpec()})
		},
		"autopilot.Service.Test": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			// A test runs only while Autopilot is on. Its watch is an inbox list alone, so the
			// test reads nothing from GitHub.
			_, err := c.Settings.SetAutopilotEnabled(ctx, true)
			require.NoError(t, err)

			return c.Autopilot.Test(ctx, autopilot.Draft{Name: "Bound test", Spec: boundSpec()})
		},
		"autopilot.Service.Activity": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound activity")

			return c.Autopilot.Activity(ctx, 0, 0)
		},
		"autopilot.Service.ActivityFrom": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound activity from")

			return c.Autopilot.ActivityFrom(ctx, 0, 0, 0)
		},
		"autopilot.Service.ItemHistory": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound history")

			return c.Autopilot.ItemHistory(ctx, ids.item)
		},
		"autopilot.Service.RoutineNames": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			boundRoutine(ctx, t, c, "Bound names")

			return c.Autopilot.RoutineNames(ctx)
		},
		"autopilot.Service.LatestMatches": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound latest")

			return c.Autopilot.LatestMatches(ctx, []int64{ids.item})
		},
		"autopilot.Service.Upcoming": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Autopilot.Upcoming(ctx, []int64{ids.item})
		},
		"autopilot.Service.Explain": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Autopilot.Explain(ctx, boundRoutine(ctx, t, c, "Bound explain").ID, ids.item)
		},
		"autopilot.Service.Templates": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Templates(ctx)
		},
		"autopilot.Service.FromItem": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			return c.Autopilot.FromItem(ctx, ids.item)
		},
		"autopilot.Service.DraftReadiness": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.DraftReadiness(ctx, autopilot.Draft{Name: "Bound readiness", Spec: boundSpec()})
		},
		"autopilot.Service.DeclineGraduate": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.DeclineGraduate(ctx, boundRoutine(ctx, t, c, "Bound graduate").ID)
		},
		"autopilot.Service.PreviewImport": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.PreviewImport(ctx, boundBundle(ctx, t, c, "Bound preview import"))
		},
		"autopilot.Service.Import": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Import(ctx, autopilot.ImportRequest{Path: boundBundle(ctx, t, c, "Bound import")})
		},
		"prompts.Service.AddStarter": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Prompts.AddStarter(ctx, prompts.StarterResolveConflicts)
		},
		"autopilot.Service.Engine": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Engine(ctx)
		},
		"autopilot.Service.Glance": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.Glance(ctx)
		},
		"autopilot.Service.NeedsYou": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound needs you")

			return c.Autopilot.NeedsYou(ctx)
		},
		"autopilot.Service.Readiness": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			boundRoutine(ctx, t, c, "Bound readiness")

			return c.Autopilot.Readiness(ctx)
		},
		"autopilot.Service.CheckReadiness": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.CheckReadiness(ctx)
		},
		"autopilot.Service.PreviewActions": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			labels := boundSpec()
			labels.Steps = []spec.Step{{GitHub: []spec.GitHubAction{{Labels: &spec.LabelsAction{Add: []string{"bug"}}}}}}

			return c.Autopilot.PreviewActions(ctx, autopilot.Draft{Name: "Bound preview", Spec: labels}, ids.item)
		},
		"autopilot.Service.Working": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound working")

			return c.Autopilot.Working(ctx)
		},
		"autopilot.Service.RunEvents": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			page, err := c.Autopilot.RunEvents(ctx, 999, 0)
			require.Error(t, err, "a run the history doesn't hold has no events")

			return page, nil
		},
		"autopilot.Service.MyScripts": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			return c.Autopilot.MyScripts(ctx)
		},
		"autopilot.Service.RunEventsBefore": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			page, err := c.Autopilot.RunEventsBefore(ctx, 999, 100)
			require.Error(t, err, "a run the history doesn't hold has no earlier events")

			return page, nil
		},
		"autopilot.Service.RunDiff": func(ctx context.Context, c *Core, _ seededItems) (any, error) {
			diff, err := c.Autopilot.RunDiff(ctx, 999)
			require.Error(t, err, "a run the history doesn't hold has no changes")

			return diff, nil
		},
		"autopilot.Service.RunView": func(ctx context.Context, c *Core, ids seededItems) (any, error) {
			boundMatch(ctx, t, c, ids.item, "Bound run view")

			var runID int64
			require.NoError(t, c.DB.QueryRowContext(ctx, `SELECT MAX(id) FROM autopilot_runs`).Scan(&runID))

			return c.Autopilot.RunView(ctx, runID)
		},
	}
}

// boundMatch records a match of a routine named name on the item, with a run, a local
// step's effect, and the item left alone.
func boundMatch(ctx context.Context, t *testing.T, c *Core, itemID int64, name string) {
	t.Helper()

	r := boundRoutine(ctx, t, c, name)
	now := time.Now().UTC()

	res, err := c.DB.ExecContext(ctx, `INSERT INTO autopilot_matches (routine_id, item_id, repo_owner, repo_name, kind,
		number, fire_key, state, created_at, updated_at, decided_at) VALUES (?, ?, 'acme-org', 'example-repo', 'pr', 1,
		'appears:item', 'running', ?, ?, ?)`, r.ID, itemID, now, now, now)
	require.NoError(t, err)

	match, err := res.LastInsertId()
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO autopilot_runs (match_id, routine_id, item_id, runner, status,
		queued_at, updated_at) VALUES (?, ?, ?, 'background', 'ended', ?, ?)`, match, r.ID, itemID, now, now)
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO autopilot_effects (match_id, routine_id, item_id, action, applied_at)
		VALUES (?, ?, ?, 'pin', ?)`, match, r.ID, itemID, now)
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO autopilot_hands_off (routine_id, item_id, since, why)
		VALUES (?, ?, ?, 'You unpinned what it pinned.')`, r.ID, itemID, now)
	require.NoError(t, err)
}

// boundSpec is a routine that tells the user when one of their pull requests' checks
// fail.
func boundSpec() spec.Spec {
	return spec.Spec{
		Version: spec.Version,
		Watch:   spec.Watch{Sources: []spec.Source{{Lists: []catalog.ListSource{catalog.SourceAuthored}}}},
		Trigger: spec.Trigger{Event: catalog.EventChecksFailed},
		Steps:   []spec.Step{{Notify: &spec.NotifyStep{Note: "Have a look"}}},
	}
}

// boundRoutine saves a routine named name over boundSpec, and returns it.
func boundRoutine(ctx context.Context, t *testing.T, c *Core, name string) autopilot.Routine {
	t.Helper()

	got, err := c.Autopilot.Save(ctx, autopilot.Draft{Name: name, Spec: boundSpec()})
	require.NoError(t, err)

	return got
}

// boundBundle exports a routine named name, with its prompts, to a file, and returns where.
func boundBundle(ctx context.Context, t *testing.T, c *Core, name string) string {
	t.Helper()

	r := boundRoutine(ctx, t, c, name)
	path := filepath.Join(t.TempDir(), "routines.json")

	_, err := c.Autopilot.Export(ctx, path, []int64{r.ID}, true)
	require.NoError(t, err)

	return path
}

// unreachedBound are the bound methods with a list or a map in their result that
// boundCalls does not call, each with why: they need GitHub, a clone, or a terminal, which
// the tests do not have. Their results come from the same code as a method that is called.
func unreachedBound() map[string]string {
	return map[string]string{
		"describeit.Service.Send": "starts a turn of Claude Code, which the tests do not have; its conversation is " +
			"built as Conversation's",
		"describeit.Service.Events": "reads a turn's stream, and only Send, which starts Claude Code, makes a turn; " +
			"its page's lists are filled as an ended turn's are",
		"describeit.Service.InstallPlugin": "runs Claude Code's plugin install, which the tests do not have, from an " +
			"app in a stable place; its states are Plugins'",
		"describeit.Service.RemovePlugin": "runs Claude Code's plugin commands, which the tests do not have; its " +
			"states are Plugins'",
		"integrations.Service.CheckAgain":   "reads the user's login shell and GitHub; its result is built as List's",
		"integrations.Service.Install":      "downloads from GitHub; its tools are built as List's",
		"integrations.Service.Update":       "runs a tool's own updater or downloads from GitHub; its tools are built as List's",
		"integrations.Service.Reinstall":    "downloads from GitHub; its tools are built as List's",
		"integrations.Service.Trash":        "moves a copy of a tool through Finder; its result is built as List's",
		"autopilot.Service.Approve":         "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.ApproveBacklog":  "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.SkipBacklog":     "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.PostAsComment":   "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.TryAgain":        "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.Skip":            "applied by the engine's loop, which runs as deferred work; its match is built as Activity's",
		"autopilot.Service.RunNow":          "applied by the engine's loop, which runs as deferred work; its match is built as Activity's",
		"autopilot.Service.RunOnMatches":    "applied by the engine's loop, which runs as deferred work; its matches are built as Activity's",
		"autopilot.Service.Undo":            "applied by the engine's loop, which runs as deferred work; its result starts its lists empty",
		"autopilot.Service.PreviewRun":      "plans a launch in a stored item's clone, which the tests do not have; nonNilPreview fills its lists",
		"inbox.Service.Refresh":             "reads GitHub; its snapshot is built as Snapshot's",
		"inbox.Service.RefreshItem":         "reads GitHub; its snapshot is built as Snapshot's",
		"inbox.Service.Unassign":            "edits GitHub; its snapshot is built as Snapshot's",
		"inbox.Service.RemoveReviewRequest": "edits GitHub; its snapshot is built as Snapshot's",
		"inbox.Service.Nudge":               "edits GitHub; its snapshot is built as Snapshot's",
		"fixes.Service.TellAuthor":          "edits GitHub; its pass is built as Recent's",
		"inbox.Service.NoteNudges":          "needs the account GitHub signed in, which the fixture stores none of; its snapshot is built as Snapshot's",
		"inbox.Service.CheckFiles":          "reads GitHub; nil for an item whose files are not checked",
		"inbox.Service.StoredFiles":         "nil for an item whose files are not checked",
		"launcher.Service.Preview":          "needs a clone; its resolution is built as Resolve's",
		"launcher.Service.LinkClone":        "needs a clone's remotes; its location is built as settings' PreviewCloneLocation's",
		"launcher.Service.Launch":           "opens a terminal",
		"launcher.Service.ResolveRepo":      "needs a clone's remotes; its resolution is built as Resolve's",
		"launcher.Service.PreviewRepo":      "needs a clone's remotes; its preview is built as Preview's",
		"launcher.Service.LaunchRepo":       "opens a terminal; its result is Launch's",
		"launcher.Service.Resume":           "opens a terminal",
		"launcher.Service.TakeOver":         "stops a background run and opens a terminal; its result is Resume's",
		"worktrees.Service.Remove":          "needs a worktree to remove; its result starts its lists empty, as RemoveAllClean's",
		"worktrees.Service.ForceRemove":     "needs a dirty worktree; its result is built as Remove's",
		"worktrees.Service.CleanUp":         "reads GitHub; its result is built as CleanUpFinished's",
		"worktrees.Service.MergedBranches":  "reads GitHub; it starts its list empty, as DeleteBranches does",
		"review.Service.Refresh":            "reads GitHub; its review is built as Open's",
		"review.Service.ReadAgain":          "reads GitHub; its review is built as Open's",
		"review.Service.Act":                "edits GitHub; its steps start empty",
		"review.Service.LearnReviewers":     "reads GitHub; its result is built as ReviewerCandidates'",
		"review.Service.LearnAssignees":     "reads GitHub; its result is built as AssigneeCandidates'",
		"advisories.Service.Refresh":        "reads GitHub; its advisory is built as Open's",
		"advisories.Service.ReadAgain":      "reads GitHub; its advisory is built as Open's",
		"advisories.Service.Act":            "edits GitHub; its advisory is built as Open's",
		"issues.Service.LearnAssignees":     "reads GitHub; its result is built as AssigneeCandidates'",
		"issues.Service.Refresh":            "reads GitHub; its issue is built as Open's",
		"issues.Service.ReadAgain":          "reads GitHub; its issue is built as Open's",
		"issues.Service.Earlier":            "reads GitHub; its items are converted as Open's",
		"review.Service.Earlier":            "reads GitHub; its items are converted as Open's",
		"issues.Service.Act":                "edits GitHub; its steps start empty",
		"issues.Service.Labels":             "reads GitHub; its labels start empty, and an error returns them empty",
		"release.Service.Candidates":        "scans the clone root and reads GitHub; its lists start empty",
		"release.Service.Prepare":           "needs a clone of a GitHub repository; Decide starts every list empty",
		"hooks.Service.InstallAll":          "needs go-pre-commit; its lines start empty",
	}
}

// firstPrompt returns the first stored prompt.
func firstPrompt(ctx context.Context, t *testing.T, c *Core) prompts.Prompt {
	t.Helper()

	all, err := c.Prompts.List(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, all)

	return all[0]
}

// firstInput returns the first stored prompt as the editor would save it.
func firstInput(ctx context.Context, t *testing.T, c *Core) prompts.Input {
	t.Helper()

	p := firstPrompt(ctx, t, c)

	return prompts.Input{
		Name: p.Name, Nickname: p.Nickname, AppliesTo: p.AppliesTo, Body: p.Body, Models: p.Models, Effort: p.Effort,
		PlanMode: p.PlanMode, Worktree: p.Worktree, ExtraFlags: p.ExtraFlags,
	}
}

// exitError is a program that ran and failed, as a real one exits with a status.
type exitError struct{}

func (exitError) Error() string { return "exit status 1" }

// ExitCode reports the status a failed program exits with.
func (exitError) ExitCode() int { return 1 }

// worktreeGit answers git as a clone at repo with one linked worktree would: it lists the
// main worktree and the linked one, and fails every other command, as git does in a
// clone without commits. It runs no program.
func worktreeGit(repo string) *testutil.Runner {
	listed := "worktree " + repo + "\x00HEAD " + strings.Repeat("a", 40) + "\x00branch refs/heads/main\x00\x00" +
		"worktree " + filepath.Join(repo, ".claude", "worktrees", "scratch") + "\x00HEAD " + strings.Repeat("b", 40) +
		"\x00branch refs/heads/worktree-scratch\x00\x00"

	return &testutil.Runner{Script: func(_ context.Context, argv []string) ([]byte, []byte, error) {
		if slices.Contains(argv, "worktree") && slices.Contains(argv, "list") {
			return []byte(listed), nil, nil
		}

		return nil, []byte("not run"), exitError{}
	}}
}

// seedBound returns a core whose database holds the seeded items, a notification, and a
// worktree cleanup, and whose clone root, ~/projects, holds a clone with a linked
// worktree, so every list a bound call returns has an element to look inside.
func seedBound(t *testing.T) (*Core, seededItems) {
	t.Helper()

	ctx := t.Context()
	home := testutil.RealTempDir(t)
	repo := filepath.Join(home, "projects", "example-repo")
	testutil.MakeClaudeDirs(t, home, ".claude", "projects/example-repo/.git",
		"projects/example-repo/.claude/worktrees/scratch", "work/web/.git", "src/acme-org/tool/.git")
	// The linked worktree git registers, which tells the listing the clone is worth listing.
	testutil.WriteFile(t, filepath.Join(repo, ".git", "worktrees", "scratch", "gitdir"),
		filepath.Join(repo, ".claude", "worktrees", "scratch", ".git")+"\n")
	// A go-pre-commit config, so the Hooks page lists the clone.
	testutil.WriteFile(t, filepath.Join(repo, ".github", ".env.base"), "ENABLE_GO_PRE_COMMIT=true\n")
	// A t3.json, so Repo scripts lists a script.
	testutil.WriteFile(t, filepath.Join(repo, "t3.json"), `{"scripts": [{"name": "Test", "command": "magex test"}]}`)

	opts := testOptions(t)
	opts.Home = home
	opts.Runner = worktreeGit(repo)
	c := bootstrap(t, opts)

	now := time.Now()
	stored := func(kind item.Kind, number int, repoName string) inbox.FixtureItem {
		return inbox.FixtureItem{
			IsPR: kind == item.KindPR, NodeID: "NODE_" + strconv.Itoa(number), Number: number,
			Title:     "Fix the login redirect",
			URL:       "https://github.com/acme-org/" + repoName + "/issues/" + strconv.Itoa(number),
			CreatedAt: now, UpdatedAt: now, HeadRef: "fix-login", AuthorLogin: "octo-other",
			AuthorAssociation: "CONTRIBUTOR", RepoOwner: boundOwner, RepoName: repoName,
			ReviewRequested: true,
			Details:         &github.ItemDetails{HeadOID: "abc123"},
		}
	}

	ids, err := inbox.StoreFixture(ctx, c.DB, inbox.Fixture{
		Viewer: "octo-user",
		Items:  []inbox.FixtureItem{stored(item.KindPR, 7, "example-repo"), stored(item.KindIssue, 8, "stuck-repo")},
	})
	require.NoError(t, err)

	// Launch defaults edited by hand into a flag the agent refuses, so the issue in that
	// repository cannot resolve.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO launch_defaults (owner, name, agent_args, created_at, updated_at)
		VALUES ('acme-org', 'stuck-repo', '{"claude": ["--model"]}', ?, ?)`, now, now)
	require.NoError(t, err)

	_, err = notify.NewStore(c.DB).Record(ctx, now, []inbox.Arrival{{
		Kind: inbox.ArrivalWoke, ItemID: ids[0], ItemKind: item.KindPR, RepoOwner: boundOwner,
		RepoName: "example-repo", Number: 7, Title: "Fix the login redirect", Author: "octo-other",
		Woke: snooze.Reasons{Review: snooze.ReviewApproved},
	}})
	require.NoError(t, err)

	// And one about no item: a release that reached GitHub.
	_, err = notify.NewStore(c.DB).RecordEvent(ctx, now, notify.Entry{
		Kind: notify.KindReleaseDone, Title: "v1.4.3 is on GitHub", RepoOwner: boundOwner, RepoName: "example-repo",
	})
	require.NoError(t, err)

	// And one about a run that failed, which names the run.
	_, err = notify.NewStore(c.DB).RecordEvent(ctx, now.Add(time.Second), notify.Entry{
		Kind: notify.KindRunFailed, Title: "A script failed: Lint", Body: "It exited with status 1.",
		RepoOwner: boundOwner, RepoName: "example-repo", RunID: 1, RunStarted: clock.Format(now),
	})
	require.NoError(t, err)

	require.NoError(t, worklog.New(c.DB, nil).RecordCleanup(ctx, worklog.Cleanup{
		CleanedAt: now, Repo: "example-repo", Worktree: "pr-7", Head: "abc123", ItemKind: string(item.KindPR),
		ItemOwner: boundOwner, ItemName: "example-repo", ItemNumber: 7, ItemState: string(worktrees.ItemMerged),
	}))

	// The review sheet's cache of the pull request, as a refresh leaves it, as sparse as an
	// older build's but for a review in its conversation.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO review_diffs (item_id, head_oid, total, complete, context, context_at,
		fetched_at, used_at) VALUES (?, 'abc123', 1, 1,
		'{"head":"abc123","state":"OPEN","timeline":[{"kind":"reviewed","id":"PRR_1","body":"Nice."}]}', ?, ?, ?)`,
		ids[0], now, now, now)
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO review_diff_files (item_id, position, path, status, additions, patch)
		VALUES (?, 0, 'login.go', 'modified', 1, '@@ -1 +1 @@
-a
+b')`, ids[0])
	require.NoError(t, err)

	// The issue sheet's cache of the issue, as sparse as an older build's but for a comment
	// in its conversation.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO issue_views (item_id, view, bytes, fetched_at, used_at)
		VALUES (?, '{"state":"OPEN","timeline":[{"kind":"comment","id":"IC_1","body":"Can repro."}]}', 80, ?, ?)`,
		ids[1], now, now)
	require.NoError(t, err)

	// A GitHub notification about the pull request, as a pass of the account's leaves it.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO gh_threads (account_login, thread_id, reason, unread, updated_at,
		subject_type, subject_title, repo_owner, repo_name, item_kind, number, seen_at) VALUES ('octo-user',
		20000000001, 'review_requested', 1, ?, 'PullRequest', 'Fix the login redirect', 'acme-org', 'example-repo',
		'pr', 7, ?)`, now, now)
	require.NoError(t, err)
	require.NoError(t, prefsstore.New(c.DB, nil).Set(ctx, ghthreads.KeySync, `{"account":"octo-user","access":"ok"}`))

	// A run that ended, with its result as sparse as an older build's, and a release whose
	// outcome is as sparse.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO script_runs (id, kind, title, dir, argv, status, exit_code, result,
		started_at, finished_at) VALUES (1, 'script', 'Lint', '/work/example-repo', '["/usr/local/bin/magex","lint"]',
		'failed', 1, '{}', ?, ?)`, now, now)
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO script_runs (id, kind, title, dir, argv, status, exit_code, result,
		started_at, finished_at) VALUES (2, 'release', 'Release v1.4.3', '/work/example-repo',
		'["/usr/local/bin/magex","version:bump"]', 'failed', 0, '{"outcome":{"kind":"notPushed","tag":"v1.4.3"}}', ?, ?)`,
		now, now)
	require.NoError(t, err)

	// A hooks action and a checks run whose results are as sparse.
	_, err = c.DB.ExecContext(ctx, `INSERT INTO script_runs (id, kind, title, dir, argv, status, exit_code, result,
		started_at, finished_at) VALUES (3, 'hooks', 'Install the hook', '/work/example-repo',
		'["/usr/local/bin/go-pre-commit","install"]', 'succeeded', 0,
		'{"outcome":{"action":"install","outcome":"installed"}}', ?, ?),
		(4, 'checks', 'Checks · all files', '/work/example-repo', '["/usr/local/bin/go-pre-commit","run"]',
		'failed', 1, '{"outcome":{"scope":"all","checks":[{"name":"eof","state":"failed"}],"changed":[{"path":"a"}]}}', ?, ?)`,
		now, now, now, now)
	require.NoError(t, err)

	seedOutsideProposal(t, opts.Paths.Describe, now)
	seedSecurity(t, c, now)

	return c, seededItems{item: ids[0], stuck: ids[1]}
}

// boundSecretAlert is the key of the secret scanning alert seedSecurity stores.
const boundSecretAlert = "secret-scanning:acme-org/example-repo#3"

// seedSecurity turns the Security tab on and stores, at now, the alerts of one repository
// the sweep reads, as sparse as a build that stored less would leave them: a Dependabot
// alert snoozed, a code scanning one, and a secret dismissed, with a read refused for want
// of a scope.
func seedSecurity(t *testing.T, c *Core, now time.Time) {
	t.Helper()

	ctx := t.Context()
	_, err := c.Settings.SetSecurityEnabled(ctx, true)
	require.NoError(t, err)

	for _, list := range []string{"dependabot", "code-scanning", "secret-scanning", "generic-secrets"} {
		_, err = c.DB.ExecContext(ctx, `INSERT INTO security_repo_caps (repo_owner, repo_name, list, read, read_at)
			VALUES ('acme-org', 'example-repo', ?, 'needs-scope', ?)`, list, now)
		require.NoError(t, err)
	}

	_, err = c.DB.ExecContext(ctx, `INSERT INTO security_alerts (repo_owner, repo_name, kind, number, severity,
		group_key, first_seen_at, last_seen_at) VALUES
		('acme-org', 'example-repo', 'dependabot', 1, 'high', 'GHSA-aaaa-aaaa-aaaa', ?, ?),
		('acme-org', 'example-repo', 'code-scanning', 2, 'low', 'CodeQL/go/a', ?, ?),
		('acme-org', 'example-repo', 'secret-scanning', 3, 'critical', 'password', ?, ?)`,
		now, now, now, now, now, now)
	require.NoError(t, err)

	_, err = c.DB.ExecContext(ctx, `INSERT INTO security_triage (target, key, snoozed_until, dismissed_at, updated_at)
		VALUES ('card', 'dependabot:GHSA-aaaa-aaaa-aaaa', ?, NULL, ?), ('alert', ?, NULL, ?, ?)`,
		now.Add(time.Hour), now, boundSecretAlert, now, now)
	require.NoError(t, err)
}

// seedOutsideProposal writes a proposal from the user's own Claude Code into Describe it's
// folder at describe, made at now, with every part a card shows: a new prompt, a routine,
// a settings change, and a rules change.
func seedOutsideProposal(t *testing.T, describe string, now time.Time) {
	t.Helper()

	one := 1
	data, err := kit.EncodeProposalFile(kit.ProposalFile{
		ID: "20261120T053103Z-9f2c4100ab31", At: now, SnapshotAt: now, Where: boundRepo,
		Proposal: kit.Proposal{
			Summary: "Tells you when your checks fail, and runs one agent at a time.",
			Prompts: []kit.NewPrompt{{
				Name: "Explain a failure", Nickname: "Explain", Purpose: kit.PurposeAgent, AppliesTo: kit.AppliesToPR,
				Body: "Explain why the checks failed.",
			}},
			Routines: []kit.RoutineChange{{Name: "Tell me", Spec: boundSpec()}},
			Settings: &kit.SettingsChange{AgentsAtOnce: &one},
			Rules:    &kit.RulesChange{Trust: []string{"renovate"}},
		},
	})
	require.NoError(t, err)

	dir := filepath.Join(describe, "proposals", "outside")
	require.NoError(t, os.MkdirAll(dir, appdata.PrivateDirPerm))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "20261120T053103Z-9f2c4100ab31.json"), data, appdata.PrivateFilePerm))
}

func TestBoundResultsHoldNoNullLists(t *testing.T) {
	t.Parallel()

	c, ids := seedBound(t)
	calls := boundCalls(t)

	for _, name := range slices.Sorted(maps.Keys(calls)) {
		got, err := calls[name](t.Context(), c, ids)
		require.NoError(t, err, name)

		for _, path := range nullLists(reflect.ValueOf(got), name) {
			assert.Fail(t, "a list or map the window reads is null", path)
		}
	}

	assertEveryListIsCalled(t, c, calls)
}

// assertEveryListIsCalled checks that boundCalls or unreachedBound names every bound
// method with a list or a map in its result, and nothing else, so a new method is not
// left out.
func assertEveryListIsCalled(t *testing.T, c *Core, calls map[string]boundCall) {
	t.Helper()

	unreached := unreachedBound()
	holding := map[string]bool{}

	for _, svc := range c.Services() {
		v := reflect.ValueOf(svc)
		for i := range v.NumMethod() {
			m := v.Type().Method(i)
			if !resultHoldsLists(m.Type) {
				continue
			}

			name := v.Type().Elem().String() + "." + m.Name
			holding[name] = true

			_, called := calls[name]
			_, skipped := unreached[name]
			assert.True(t, called || skipped, "%s returns a list or a map: call it in boundCalls", name)
		}
	}

	for name := range calls {
		assert.True(t, holding[name], "boundCalls names %s, which is not a bound method with a list", name)
	}

	for name := range unreached {
		assert.True(t, holding[name], "unreachedBound names %s, which is not a bound method with a list", name)
	}
}

// resultHoldsLists reports whether a method's results, its error aside, hold a list or a
// map the window would read.
func resultHoldsLists(method reflect.Type) bool {
	for out := range method.Outs() {
		if holdsList(out, map[reflect.Type]bool{}) {
			return true
		}
	}

	return false
}

// holdsList reports whether a value of type t can hold a slice or a map, directly or in a
// field the JSON encoding writes.
func holdsList(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}

	seen[t] = true
	kind := t.Kind()

	if kind == reflect.Slice || kind == reflect.Map {
		return true
	}

	if kind == reflect.Pointer || kind == reflect.Array {
		return holdsList(t.Elem(), seen)
	}

	return kind == reflect.Struct &&
		slices.ContainsFunc(encodedFields(t), func(f reflect.StructField) bool { return holdsList(f.Type, seen) })
}

// encodedFields returns the fields of the struct type t that the JSON encoding writes.
func encodedFields(t reflect.Type) []reflect.StructField {
	var out []reflect.StructField

	for f := range t.Fields() {
		if f.IsExported() && f.Tag.Get("json") != "-" {
			out = append(out, f)
		}
	}

	return out
}

// nullLists returns the path of every nil slice or map in v, which the JSON encoding
// writes as null. A nil pointer is not one: it stands for a value that is absent.
func nullLists(v reflect.Value, path string) []string {
	kind := v.Kind()

	switch {
	case (kind == reflect.Pointer || kind == reflect.Interface) && !v.IsNil():
		return nullLists(v.Elem(), path)
	case (kind == reflect.Slice || kind == reflect.Map) && v.IsNil():
		return []string{path}
	case kind == reflect.Struct:
		return fieldNulls(v, path)
	case kind == reflect.Slice:
		return elemNulls(v, path)
	case kind == reflect.Map:
		return valueNulls(v, path)
	default:
		return nil
	}
}

// fieldNulls returns nullLists for each field of the struct v the JSON encoding writes. A
// nil list or map in a field tagged omitempty is no null: the encoding leaves it out, and
// the bindings type it as optional.
func fieldNulls(v reflect.Value, path string) []string {
	fields := encodedFields(v.Type())

	out := make([]string, 0, len(fields))
	for _, f := range fields {
		value := v.FieldByIndex(f.Index)
		if omitsEmpty(f) && (value.Kind() == reflect.Slice || value.Kind() == reflect.Map) && value.IsNil() {
			continue
		}

		out = append(out, nullLists(value, path+"."+f.Name)...)
	}

	return out
}

// omitsEmpty reports whether the JSON encoding leaves f out when it is empty.
func omitsEmpty(f reflect.StructField) bool {
	_, opts, _ := strings.Cut(f.Tag.Get("json"), ",")

	return slices.Contains(strings.Split(opts, ","), "omitempty")
}

// elemNulls returns nullLists for each element of the slice v.
func elemNulls(v reflect.Value, path string) []string {
	out := make([]string, 0, v.Len())
	for i := range v.Len() {
		out = append(out, nullLists(v.Index(i), path+"["+strconv.Itoa(i)+"]")...)
	}

	return out
}

// valueNulls returns nullLists for each value of the map v.
func valueNulls(v reflect.Value, path string) []string {
	var out []string
	for key, value := range v.Seq2() {
		out = append(out, nullLists(value, path+"["+key.String()+"]")...)
	}

	return out
}

// previewBackup exports c's whole setup to a file and previews importing it back.
func previewBackup(ctx context.Context, t *testing.T, c *Core) (backup.Preview, error) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "backup.json")
	if _, err := c.Backup.Export(ctx, path, backup.Sections()); err != nil {
		return backup.Preview{}, err
	}

	return c.Backup.Preview(ctx, path)
}
