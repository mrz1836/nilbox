package devtools

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mrz1836/nilbox/internal/github"
	"github.com/mrz1836/nilbox/internal/repo"
	"github.com/mrz1836/nilbox/internal/trust"
)

// The sample inbox's people, repositories, labels, and words. Every name is made up: the
// team's logins are animals', the outside contributors' and the bots' say what they are,
// and the repositories are acme-org's services, apps, and libraries and octo-user's own.
// Each repository is of an area (inboxAreas), whose items are called what such a
// repository's would be.

// The sample bots' logins: Dependabot and Renovate, which the inbox trusts by default, and
// one that syncs shared CI workflows into the org's repositories, which it doesn't.
const (
	botDependabot = "dependabot"
	botRenovate   = "renovate"
	botSync       = "workflow-sync"
)

// The areas the samples' repositories are of: acme-org's backend services, web apps,
// mobile apps, data, infrastructure, and libraries, and the user's own.
const (
	areaAPI    = "api"
	areaWeb    = "web"
	areaMobile = "mobile"
	areaData   = "data"
	areaInfra  = "infra"
	areaLib    = "lib"
	areaOwn    = "own"
)

// inboxViewer is the sample account.
func inboxViewer() github.Viewer {
	return github.Viewer{
		Login: sampleUser, Name: "Octo User", URL: "https://github.com/" + sampleUser,
		AvatarURL: "https://" + github.DefaultAvatarHost + "/u/10000001?v=4",
	}
}

// inboxAuthor is who opened a sample item: a login and its GraphQL type, a bot's picture,
// and, for a person, whether they are a collaborator of acme-org's repositories rather
// than a member of it.
type inboxAuthor struct {
	login        string
	typ          string
	avatar       string
	collaborator bool
}

// association is how GitHub relates the author to r, but for an outside contributor's,
// which their pull request says: a bot has contributed before; the user owns their own
// repositories and is a member of acme-org; a teammate is a collaborator on the user's
// repositories, and a member or a collaborator of acme-org's.
func (a inboxAuthor) association(r *inboxRepo) string {
	switch {
	case a.typ == trust.TypeBot:
		return "CONTRIBUTOR"
	case a.login == sampleUser && r.name.Owner == sampleUser:
		return trust.AssociationOwner
	case a.login == sampleUser:
		return trust.AssociationMember
	case a.collaborator || r.name.Owner == sampleUser:
		return trust.AssociationCollaborator
	default:
		return trust.AssociationMember
	}
}

// person is the person with login: a member of acme-org, or the user.
func person(login string) inboxAuthor {
	return inboxAuthor{login: login, typ: "User"}
}

// collaborator is a person who works on acme-org's repositories without being a member.
func collaborator(login string) inboxAuthor {
	a := person(login)
	a.collaborator = true

	return a
}

// inboxBot is the bot with login, its picture on the avatar host numbered app.
func inboxBot(login string, app int) inboxAuthor {
	return inboxAuthor{
		login: login, typ: trust.TypeBot,
		avatar: "https://" + github.DefaultAvatarHost + "/in/" + strconv.Itoa(app) + "?v=4",
	}
}

// inboxTeammates are the user's team: nine people, two of them collaborators.
func inboxTeammates() []inboxAuthor {
	return []inboxAuthor{
		person("river-otter"), person("night-owl"), person("red-panda"), person("snow-fox"), person("blue-heron"),
		collaborator("sea-turtle"), person("grey-wolf"), collaborator("moss-frog"), person("sun-bear"),
	}
}

// inboxOutsiders are the people who open pull requests from forks of the public
// repositories.
func inboxOutsiders() []inboxAuthor {
	return []inboxAuthor{person("drive-by-dev"), person("first-timer"), person("patch-pilot")}
}

// inboxTeams are the slugs of acme-org's teams that pull requests ask to review, the user
// a member of each.
func inboxTeams() []string {
	return []string{"platform", "payments", "web", "mobile", "infra", "data"}
}

// inboxRepoSpec is a row of the samples' repository table: an owner and name, its area,
// what the repository is for, its language, and whether it is public and runs no checks.
type inboxRepoSpec struct {
	owner       string
	name        string
	area        string
	description string
	language    string
	public      bool
	noCI        bool
}

// inboxRepoSpecs are the samples' repositories: acme-org's services, apps, and libraries,
// then octo-user's own.
func inboxRepoSpecs() []inboxRepoSpec {
	const golang, ts, py = "Go", "TypeScript", "Python"

	org := func(area, name, description, language string, public bool) inboxRepoSpec {
		return inboxRepoSpec{
			owner: sampleOrg, name: name, area: area, description: description, language: language, public: public,
		}
	}

	own := func(area, name, description, language string, public, noCI bool) inboxRepoSpec {
		return inboxRepoSpec{
			owner: sampleUser, name: name, area: area, description: description, language: language, public: public,
			noCI: noCI,
		}
	}

	return []inboxRepoSpec{
		org(areaAPI, "billing-api", "Invoices, subscriptions, and payment webhooks.", golang, false),
		org(areaWeb, "web-app", "The customer-facing web app.", ts, false),
		org(areaMobile, "mobile-ios", "The iOS app.", "Swift", false),
		org(areaMobile, "mobile-android", "The Android app.", "Kotlin", false),
		org(areaAPI, "auth-service", "Sign-in, sessions, and tokens.", golang, false),
		org(areaAPI, "payments-gateway", "Talks to the payment providers.", golang, false),
		org(areaAPI, "search-indexer", "Builds and serves the search index.", "Rust", false),
		org(areaAPI, "notifications", "Email, push, and in-app notifications.", golang, false),
		org(areaWeb, "design-system", "Shared UI components and tokens.", ts, true),
		org(areaWeb, "docs-site", "The public documentation.", ts, true),
		org(areaInfra, "infra-terraform", "Cloud infrastructure as code.", "HCL", false),
		org(areaData, "data-pipeline", "Nightly extracts, transforms, and loads.", py, false),
		org(areaWeb, "analytics-dashboard", "Internal metrics dashboards.", ts, false),
		org(areaWeb, "admin-console", "Back-office tools for support.", ts, false),
		org(areaAPI, "api-gateway", "Routing, rate limits, and auth at the edge.", golang, false),
		org(areaAPI, "inventory-service", "Stock levels and warehouse sync.", "Kotlin", false),
		org(areaAPI, "shipping-service", "Rates, labels, and tracking.", golang, false),
		org(areaAPI, "user-profiles", "Profiles, preferences, and avatars.", golang, false),
		org(areaLib, "feature-flags", "A small feature flag library.", golang, true),
		org(areaData, "ml-models", "Ranking and fraud models.", py, false),
		org(areaLib, "cli", "The command-line client.", golang, true),
		org(areaLib, "sdk-go", "The Go SDK.", golang, true),
		org(areaLib, "sdk-js", "The JavaScript SDK.", ts, true),
		org(areaLib, "sdk-python", "The Python SDK.", py, true),
		org(areaWeb, "status-page", "The public status page.", ts, true),
		org(areaLib, "load-tester", "Load tests for the public API.", golang, true),
		org(areaWeb, "email-templates", "Transactional email templates.", "HTML", false),
		org(areaInfra, "release-tools", "Release automation.", golang, false),
		own(areaOwn, "dotfiles", "My shell and editor setup.", "Shell", true, true),
		own(areaOwn, "notes", "Things I want to remember.", "", true, true),
		own(areaOwn, "blog", "My blog.", ts, true, false),
		own(areaOwn, "homelab", "The servers under my desk.", "Nix", false, false),
		own(areaLib, "go-utils", "Small Go helpers I keep reaching for.", golang, true, false),
		own(areaOwn, "advent-solutions", "Advent of Code, in Rust.", "Rust", true, false),
		own(areaOwn, "recipes-app", "A recipe box for the kitchen iPad.", "Swift", true, true),
		own(areaOwn, "scratch", "Experiments.", golang, false, false),
	}
}

// languageColor is the color GitHub shows lang in, "" for none.
func languageColor(lang string) string {
	return map[string]string{
		"Go": "#00add8", "TypeScript": "#3178c6", "Python": "#3572a5", "Swift": "#f05138", "Kotlin": "#a97bff",
		"Rust": "#dea584", "HCL": "#844fba", "HTML": "#e34c26", "Shell": "#89e051", "Nix": "#7e7eff",
	}[lang]
}

// newInboxRepo is the i-th repository of the table, as of start: what the inbox query
// reads of it, and its first number.
func newInboxRepo(i int, spec inboxRepoSpec, start time.Time) *inboxRepo {
	own := spec.owner == sampleUser

	visibility := "PRIVATE"
	if spec.public {
		visibility = "PUBLIC"
	}

	branch := "main"
	if i%11 == 3 {
		branch = "develop"
	}

	gh := github.Repository{
		NodeID: "R_sample" + strconv.Itoa(1000+i), Description: spec.description, Visibility: visibility,
		DefaultBranch: branch, ViewerPermission: inboxPermission(i, own), ViewerMergeMethod: "SQUASH",
		MergeCommitAllowed: own, SquashMergeAllowed: true, RebaseMergeAllowed: i%3 == 0, AutoMergeAllowed: !own,
		DeleteBranchOnMerge: true, AllowUpdateBranch: true, Language: spec.language,
		LanguageColor: languageColor(spec.language),
		PushedAt:      start.Add(-time.Duration(7+(i*53)%600) * time.Minute).Truncate(time.Second),
	}

	base := 20 + (i*131)%1700

	return &inboxRepo{
		name: repo.Name{Owner: spec.owner, Repo: spec.name}, repo: gh, area: spec.area, lang: spec.language,
		public: spec.public, noCI: spec.noCI, epic: base - 1, next: base, offset: i * 5,
	}
}

// inboxPermission is the user's access to the i-th repository: all of their own, and
// write access or more to acme-org's.
func inboxPermission(i int, own bool) string {
	switch {
	case own || i%7 == 0:
		return "ADMIN"
	case i%5 == 1:
		return "MAINTAIN"
	default:
		return "WRITE"
	}
}

// inboxLabelColors are the labels the samples use, each in its color: GitHub's defaults,
// Dependabot's, and a few teams'.
func inboxLabelColors() map[string]string {
	return map[string]string{
		"bug": "#d73a4a", "enhancement": "#a2eeef", "documentation": "#0075ca", "dependencies": "#0366d6",
		"go": "#16e2e2", "javascript": "#168700", "python": "#2b67c6", "github_actions": "#000000",
		"good first issue": "#7057ff", "help wanted": "#008672", "priority: high": "#b60205",
		"priority: low": "#c2e0c6", "needs-triage": "#fbca04", "performance": "#f9d0c4", "tech-debt": "#e4e669",
		"ci": "#ededed", "breaking-change": "#5319e7", "security": "#ee0701", "community": "#c5def5",
		"refactor": "#bfdadc",
	}
}

// pullTitles are what the pull requests of a repository of area are called, by the team
// and the user.
func pullTitles(area string) []string {
	return map[string][]string{
		areaAPI: {
			"Fix rounding of prorated invoice totals", "Retry webhook deliveries with exponential backoff",
			"Paginate the audit log endpoint", "Refactor session storage behind an interface",
			"Rate limit password reset emails", "Add tracing spans around database calls",
			"Split the billing worker into two queues", "Use the shared HTTP client for outbound calls",
			"Fix a race in the notification batcher", "Store refresh tokens hashed",
			"Add a health check for the queue consumer", "Batch inventory updates from the warehouse feed",
			"Handle 429s from the payment provider", "Add idempotency keys to the charge API",
			"Speed up cold starts of the API gateway", "Fix duplicate emails on retried signups",
			"Add structured logging to the shipping service", "Speed up the search index rebuild",
		},
		areaWeb: {
			"Add dark mode to the settings page", "Fix the empty state on the dashboard",
			"Fix keyboard focus in the date picker", "Add a loading skeleton to the profile page",
			"Fix accessibility labels on icon buttons", "Show shipping estimates at checkout",
			"Add an end-to-end test for the signup flow", "Fix the broken link checker in the docs build",
			"Support WebP uploads", "Translate the onboarding emails", "Move the date helpers to the design system",
			"Add p95 latency to the service dashboard",
		},
		areaMobile: {
			"Fix a crash on rotation in settings", "Add pull to refresh on the orders list", "Cache images on disk",
			"Support dynamic type in the checkout screens", "Fix the deep link into order details",
			"Move push registration off the main thread", "Add an offline banner",
			"Fix the tab bar overlapping the home indicator",
		},
		areaData: {
			"Fix time zone drift in the nightly report", "Validate time zones in scheduled reports",
			"Drop the unused analytics events", "Backfill the missing November partitions",
			"Speed up the dedupe step with a hash join", "Retrain the fraud model on the new labels",
			"Add data quality checks to the extract", "Encrypt exports at rest",
		},
		areaInfra: {
			"Retry the Terraform state lock", "Move the staging database to the new subnet",
			"Add alerts for queue depth", "Upgrade the cluster to the next minor version",
			"Rework the release script's changelog step", "Add a dry-run mode to the migration tool",
			"Rotate the CI deploy keys", "Tighten the bastion's security group",
		},
		areaLib: {
			"Add a --json flag to the list commands", "Add pagination to the list methods",
			"Clean up stale feature flags", "Upgrade the build to Go 1.26", "Remove the deprecated v1 export call",
			"Stream large downloads instead of buffering them", "Pass a context to every public call",
			"Retry idempotent requests on a 503", "Document the retry options", "Add examples to the README",
		},
		areaOwn: {
			"Tidy up the README", "Pin the tool versions", "Add a license file", "Clean up old experiments",
			"Fix the broken links", "Switch to the new formatter", "Update the setup notes",
		},
	}[area]
}

// issueTitles are what the issues of a repository of area are called.
func issueTitles(area string) []string {
	return map[string][]string{
		areaAPI: {
			"Invoice PDF shows the wrong currency symbol", "Rate limiter counts OPTIONS requests",
			"Webhook deliveries are not retried after a 502", "Session cookie is missing SameSite",
			"Audit log misses permission changes", "Payment provider 429s fail the checkout",
			"Duplicate welcome emails after a retried signup", "Inventory counts drift after the warehouse sync",
			"Error pages show stack traces in production", "Track p95 latency per endpoint",
			"Indexer memory grows until it restarts", "Search drops results with accented names",
		},
		areaWeb: {
			"Dashboard charts are blank in Safari", "Dark mode for the admin console",
			"Sign-in page flashes unstyled on slow networks", "Date picker loses focus after picking a day",
			"Docs search finds nothing for short words", "Status page shows stale incidents",
			"Add keyboard shortcuts to the admin console", "Onboarding email links expire too soon",
		},
		areaMobile: {
			"Android app crashes on rotation in settings", "Profile pictures upload sideways from iOS",
			"Push notifications arrive twice after an update", "Order details ignore dynamic type",
			"Offline mode loses the cart",
		},
		areaData: {
			"Nightly report runs twice on DST changes", "CSV import fails on files with a BOM",
			"Remove the analytics events nobody reads", "Exports should be encrypted at rest",
			"Fraud scores drift after the holidays",
		},
		areaInfra: {
			"Terraform plan fails on the staging workspace", "Move the cron jobs off the old scheduler",
			"Upgrade every service to Go 1.26", "Load tests should cover the checkout flow",
			"Release notes miss the merged pull requests' titles", "Disk fills up on the CI runners",
		},
		areaLib: {
			"The SDK's list calls stop at 100 results", "Add a JSON output mode to the CLI",
			"Feature flag cache never expires", "Deprecate the v1 export call",
			"Document how webhook signatures are checked", "Flaky test: TestRetryBackoff times out on CI",
		},
		areaOwn: {
			"Write down how to set this up again", "Back up the config somewhere safe", "Broken links in the README",
			"Try the toolchain's next release", "Clean up the old branches", "The setup notes skip a step",
			"Pick a license", "Archive what I no longer use",
		},
	}[area]
}

// forkTitles are what outside contributors' pull requests are called.
func forkTitles() []string {
	return []string{
		"Fix a typo in the README", "Add a Homebrew section to the install docs",
		"Fix the broken example in the quick start", "Update the contributing guide",
		"Fix the link to the API reference", "Fix a panic on an empty config file",
		"Add Windows paths to the config loader", "Improve the error for a bad token",
		"Add a dark mode screenshot to the README", "Fix the build on Apple silicon",
		"Allow setting a proxy", "Handle a nil options struct",
	}
}

// titleKind is the kind of change a title names, by its first word: a fix, a feature, a
// refactor, docs, or anything else, a chore.
func titleKind(title string) string {
	first, _, _ := strings.Cut(title, " ")

	switch first {
	case "Fix", "Handle", "Retry", "Validate", "Tighten":
		return "fix"
	case "Add", "Support", "Show", "Translate", "Encrypt", "Stream", "Batch", "Allow", "Cache", "Pass":
		return "feat"
	case "Refactor", "Rework", "Split", "Move", "Use", "Clean", "Remove", "Drop", "Speed", "Paginate", "Tidy":
		return "refactor"
	case "Document", "Update", "Write":
		return "docs"
	default:
		return "chore"
	}
}

// kindLabel is the label a change of kind carries, "" for a chore.
func kindLabel(kind string) string {
	switch kind {
	case "fix":
		return "bug"
	case "feat":
		return "enhancement"
	case "refactor":
		return "refactor"
	case "docs":
		return "documentation"
	default:
		return ""
	}
}

// branchOf is the branch a pull request titled title is on: its kind, then its title in a
// few words, the first left out where it only says the kind again.
func branchOf(title string) string {
	kind := titleKind(title)
	first, rest, _ := strings.Cut(title, " ")

	if (kind == "fix" && first == "Fix") || (kind == "feat" && first == "Add") || (kind == "docs" && first == "Document") {
		return kind + "/" + slug(rest)
	}

	return kind + "/" + slug(title)
}

// slug is text in lower case, each run of anything but letters and digits a hyphen, cut
// at a word to about forty characters.
func slug(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	out := ""

	for _, w := range words {
		if out != "" && len(out)+len(w) >= 40 {
			break
		}

		if out != "" {
			out += "-"
		}

		out += w
	}

	return out
}
