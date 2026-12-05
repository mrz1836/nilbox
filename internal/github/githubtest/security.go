package githubtest

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mrz1836/nilbox/internal/repo"
)

// The Security tab's fixtures: GitHub's answers to the three security reads
// (github.Client's SecurityAlerts, CodeScanningAlerts, and SecretScanningAlerts). They are
// not recordings: they were written by hand from the shapes GitHub's schemas give and the
// probes of November 2026 measured (aliased repositories, null for one GitHub can't
// resolve with a NOT_FOUND naming its alias, dependabotUpdate's pull request or error, the
// REST lists' fields, and the words of a refusal that says a feature is off), since the
// fleet they were measured on had no alert open. Every name in them is a placeholder.

// LeakedSecret is the secret SecretScanningAnswer's first alert holds, as GitHub sends it
// when a read leaves out hide_secret=true. No part of it may survive a read: the client
// never decodes it.
const LeakedSecret = "QZJX-QZJX-QZJX-QZJX-QZJX-QZJX" //nolint:gosec // a fixture's fake secret, no credential

// Repository names the fixtures use.
const (
	acmeOrg  = "acme-org"
	octoUser = "octo-user"
)

// SecurityRepos are the repositories SecurityAlertsAnswer answers, in the order a
// SecurityAlerts read of them asks (r0 to r7, each with its setting under e0 to e7): one
// with three open alerts and fix branches; one archived with Dependabot alerts off; one
// GitHub can't resolve; one whose alerts GitHub refuses; one with more open alerts than a
// page holds, the rest on its next page (SecurityAlertPagesAnswer), whose setting GitHub
// refuses; one behind an organization's SAML single sign-on; one GitHub answered in part,
// an alert of it null with an error; and one whose alerts GitHub refuses for want of a
// scope.
func SecurityRepos() []repo.Name {
	return []repo.Name{
		{Owner: acmeOrg, Repo: "example-repo"},
		{Owner: acmeOrg, Repo: "other-repo"},
		{Owner: acmeOrg, Repo: "gone-repo"},
		{Owner: acmeOrg, Repo: "locked-repo"},
		{Owner: octoUser, Repo: "busy-repo"},
		{Owner: "octo-org", Repo: "example-repo"},
		{Owner: acmeOrg, Repo: "partial-repo"},
		{Owner: acmeOrg, Repo: "scoped-repo"},
	}
}

// SecurityFixBranches are the fix branches SecurityAlertsAnswer answers, by repository
// key: acme-org/example-repo's merged fix, its open one, and one with no pull request yet
// (f0 to f2), and octo-user/busy-repo's, whose newest pull request is a fork's (f0).
func SecurityFixBranches() map[string][]string {
	return map[string][]string{
		"acme-org/example-repo": {"worktree-sec-net-2026-11-20", "worktree-sec-yaml-2026-11-27", "worktree-sec-lib-2026-11-28"},
		"octo-user/busy-repo":   {"worktree-sec-crypto-2026-11-25"},
	}
}

// SecurityPullNumbers are the pull requests SecurityAlertsAnswer answers by number, by
// repository key: acme-org/example-repo's Dependabot pull request #12, open, its checks
// failing, which its alert still names; #13, merged, which no alert's update names any
// more; and #404, which GitHub can't find (p0 to p2).
func SecurityPullNumbers() map[string][]int {
	return map[string][]int{"acme-org/example-repo": {12, 13, 404}}
}

// SecurityAlertsAnswer is GitHub's answer to one SecurityAlerts query about
// SecurityRepos, with SecurityFixBranches and SecurityPullNumbers. Its first repository's
// alerts are a high one on a runtime dependency with Dependabot's pull request open, its
// checks failing, a critical one on a development dependency Dependabot couldn't update,
// and a low one with no patched version and nothing from Dependabot; its fix branches'
// pull requests are a merged one, its checks passing and approved, and an open one, its
// checks running and its review required.
func SecurityAlertsAnswer() []byte {
	answer := strings.Replace(securityAlertsAnswer, busyAlertsMarker, busyAlerts(101, BusyAlertsPerPage), 1)

	return []byte(strings.Replace(answer, busyCursorMarker, BusyAlertsCursor, 1))
}

// The pages of octo-user/busy-repo's open alerts: BusyAlertsOpen of them, the first
// BusyAlertsPerPage (numbered 101 on) in SecurityAlertsAnswer, which ends at
// BusyAlertsCursor, and the rest in SecurityAlertPagesAnswer.
const (
	BusyAlertsOpen    = 130
	BusyAlertsPerPage = 100
	BusyAlertsCursor  = "Y3Vyc29yOnYyOpHOAAAAZA=="
)

// SecurityAlertPagesAnswer is GitHub's answer to the page query that reads the next page
// of octo-user/busy-repo's open alerts (r0), from BusyAlertsCursor: its last
// BusyAlertsOpen - BusyAlertsPerPage alerts, with no page after them.
func SecurityAlertPagesAnswer() []byte {
	return []byte(`{"data": {"r0": {"vulnerabilityAlerts": {"totalCount": ` + strconv.Itoa(BusyAlertsOpen) + `,
		"pageInfo": {"hasNextPage": false, "endCursor": "Y3Vyc29yOnYyOpHOAAAAgg=="},
		"nodes": [` + busyAlerts(101+BusyAlertsPerPage, BusyAlertsOpen-BusyAlertsPerPage) + `]}},
		"rateLimit": {"cost": 1}}}`)
}

// CodeScanningAnswer is GitHub's answer to a CodeScanningAlerts read of
// acme-org/example-repo: a CodeQL alert of high security severity, and an OSV-Scanner
// alert from an uploaded SARIF file, whose rule gives no security severity.
func CodeScanningAnswer() []byte {
	return []byte(codeScanningAnswer)
}

// SecretScanningAnswer is GitHub's answer to a secret scanning read of
// acme-org/example-repo sent without hide_secret=true: its first alert, an active token
// pushed past push protection and found in more places, holds LeakedSecret, and its
// second, an inactive webhook URL leaked in public and in other repositories, found in an
// issue's title, holds none.
func SecretScanningAnswer() []byte {
	return []byte(secretScanningAnswer)
}

// GenericSecretScanningAnswer is GitHub's answer to a secret scanning read of
// acme-org/example-repo that names the generic types (github.GenericSecretTypes), sent
// without hide_secret=true: its first alert, a password whose validity GitHub can't check,
// holds LeakedSecret, and its second, a high-entropy string, holds none. Neither has a
// validity GitHub can check, as generic secrets' never do.
func GenericSecretScanningAnswer() []byte {
	return []byte(genericSecretScanningAnswer)
}

// GitHub's bodies for a scanning read it refuses, with the status each comes with: code
// scanning off (403) or never analyzed (404), secret scanning off (404), the alerts refused
// to an account without access (403), and a repository it can't find (404). The probes of
// November 2026 measured the first words of the two that say a feature is off ("Code
// scanning is not enabled", "Secret scanning is disabled"); the rest is written by hand.
const (
	CodeScanningNotEnabled = `{"message": "Code scanning is not enabled for this repository. Please enable code scanning ` +
		`in the repository settings.", "documentation_url": "https://docs.github.com/rest/code-scanning/code-scanning", ` +
		`"status": "403"}`
	CodeScanningNoAnalysis = `{"message": "no analysis found", "documentation_url": ` +
		`"https://docs.github.com/rest/code-scanning/code-scanning", "status": "404"}`
	SecretScanningDisabled = `{"message": "Secret scanning is disabled on this repository.", "documentation_url": ` +
		`"https://docs.github.com/rest/secret-scanning/secret-scanning", "status": "404"}`
	AlertsNotAccessible = `{"message": "Resource not accessible by personal access token", "documentation_url": ` +
		`"https://docs.github.com/rest/code-scanning/code-scanning", "status": "403"}`
	RepositoryNotFound = `{"message": "Not Found", "documentation_url": "https://docs.github.com/rest", "status": "404"}`
)

// securityAlertsAnswer is SecurityAlertsAnswer's text.
const securityAlertsAnswer = `{
    "data": {
        "r0": {
            "isArchived": false,
            "defaultBranchRef": {
                "target": {
                    "oid": "1111111111111111111111111111111111111111"
                }
            },
            "vulnerabilityAlerts": {
                "totalCount": 3,
                "pageInfo": {
                    "hasNextPage": false
                },
                "nodes": [
                    {
                        "number": 7,
                        "createdAt": "2026-11-20T09:15:00Z",
                        "vulnerableManifestPath": "go.mod",
                        "vulnerableRequirements": "= 0.30.0",
                        "dependencyScope": "RUNTIME",
                        "securityAdvisory": {
                            "ghsaId": "GHSA-2c7w-hx9m-q4vf",
                            "summary": "Excessive memory use in an HTTP/2 server",
                            "severity": "HIGH",
                            "permalink": "https://github.com/advisories/GHSA-2c7w-hx9m-q4vf",
                            "identifiers": [
                                {
                                    "type": "GHSA",
                                    "value": "GHSA-2c7w-hx9m-q4vf"
                                },
                                {
                                    "type": "CVE",
                                    "value": "CVE-2026-41234"
                                }
                            ]
                        },
                        "securityVulnerability": {
                            "vulnerableVersionRange": "< 0.31.0",
                            "package": {
                                "name": "golang.org/x/net",
                                "ecosystem": "GO"
                            },
                            "firstPatchedVersion": {
                                "identifier": "0.31.0"
                            }
                        },
                        "dependabotUpdate": {
                            "pullRequest": {
                                "number": 12,
                                "state": "OPEN",
                                "mergedAt": null,
                                "headRefName": "dependabot/go_modules/golang.org/x/net-0.31.0",
                                "statusCheckRollup": {
                                    "state": "FAILURE"
                                }
                            },
                            "error": null
                        }
                    },
                    {
                        "number": 8,
                        "createdAt": "2026-11-27T14:02:30Z",
                        "vulnerableManifestPath": "web/package-lock.json",
                        "vulnerableRequirements": "= 2.3.0",
                        "dependencyScope": "DEVELOPMENT",
                        "securityAdvisory": {
                            "ghsaId": "GHSA-8m4q-rv3w-p9jc",
                            "summary": "Code injection when parsing untrusted documents",
                            "severity": "CRITICAL",
                            "permalink": "https://github.com/advisories/GHSA-8m4q-rv3w-p9jc",
                            "identifiers": [
                                {
                                    "type": "GHSA",
                                    "value": "GHSA-8m4q-rv3w-p9jc"
                                },
                                {
                                    "type": "CVE",
                                    "value": "CVE-2026-50011"
                                }
                            ]
                        },
                        "securityVulnerability": {
                            "vulnerableVersionRange": "< 2.4.1",
                            "package": {
                                "name": "example-yaml",
                                "ecosystem": "NPM"
                            },
                            "firstPatchedVersion": {
                                "identifier": "2.4.1"
                            }
                        },
                        "dependabotUpdate": {
                            "pullRequest": null,
                            "error": {
                                "errorType": "security_update_not_possible",
                                "title": "Dependabot cannot update example-yaml to a non-vulnerable version"
                            }
                        }
                    },
                    {
                        "number": 9,
                        "createdAt": "2026-11-28T08:00:00Z",
                        "vulnerableManifestPath": "go.mod",
                        "vulnerableRequirements": "= 1.1.0",
                        "dependencyScope": null,
                        "securityAdvisory": {
                            "ghsaId": "GHSA-w5xh-c3jq-7f2r",
                            "summary": "Unbounded recursion in the template parser",
                            "severity": "LOW",
                            "permalink": "https://github.com/advisories/GHSA-w5xh-c3jq-7f2r",
                            "identifiers": [
                                {
                                    "type": "GHSA",
                                    "value": "GHSA-w5xh-c3jq-7f2r"
                                }
                            ]
                        },
                        "securityVulnerability": {
                            "vulnerableVersionRange": ">= 1.0.0, < 1.2.3",
                            "package": {
                                "name": "github.com/acme-org/example-lib",
                                "ecosystem": "GO"
                            },
                            "firstPatchedVersion": null
                        },
                        "dependabotUpdate": null
                    }
                ]
            },
            "f0": {
                "nodes": [
                    {
                        "number": 45,
                        "state": "MERGED",
                        "mergedAt": "2026-11-21T12:18:02Z",
                        "isCrossRepository": false,
                        "statusCheckRollup": {
                            "state": "SUCCESS"
                        },
                        "reviewDecision": "APPROVED"
                    }
                ]
            },
            "f1": {
                "nodes": [
                    {
                        "number": 46,
                        "state": "OPEN",
                        "mergedAt": null,
                        "isCrossRepository": false,
                        "statusCheckRollup": {
                            "state": "PENDING"
                        },
                        "reviewDecision": "REVIEW_REQUIRED"
                    }
                ]
            },
            "f2": {
                "nodes": []
            },
            "p0": {
                "number": 12,
                "state": "OPEN",
                "mergedAt": null,
                "headRefName": "dependabot/go_modules/golang.org/x/net-0.31.0",
                "statusCheckRollup": {
                    "state": "FAILURE"
                }
            },
            "p1": {
                "number": 13,
                "state": "MERGED",
                "mergedAt": "2026-11-28T04:58:11Z",
                "headRefName": "dependabot/npm_and_yarn/web/example-yaml-2.4.1",
                "statusCheckRollup": null
            },
            "p2": null
        },
        "e0": {
            "hasVulnerabilityAlertsEnabled": true
        },
        "r1": {
            "isArchived": true,
            "defaultBranchRef": null,
            "vulnerabilityAlerts": {
                "totalCount": 0,
                "pageInfo": {
                    "hasNextPage": false
                },
                "nodes": []
            }
        },
        "e1": {
            "hasVulnerabilityAlertsEnabled": false
        },
        "r2": null,
        "e2": null,
        "r3": {
            "isArchived": false,
            "defaultBranchRef": {
                "target": {
                    "oid": "2222222222222222222222222222222222222222"
                }
            },
            "vulnerabilityAlerts": null
        },
        "e3": {
            "hasVulnerabilityAlertsEnabled": true
        },
        "r4": {
            "isArchived": false,
            "defaultBranchRef": {
                "target": {
                    "oid": "3333333333333333333333333333333333333333"
                }
            },
            "vulnerabilityAlerts": {
                "totalCount": 130,
                "pageInfo": {
                    "hasNextPage": true,
                    "endCursor": "busy-cursor"
                },
                "nodes": [
                    busy-alerts
                ]
            },
            "f0": {
                "nodes": [
                    {
                        "number": 77,
                        "state": "OPEN",
                        "mergedAt": null,
                        "isCrossRepository": true
                    }
                ]
            }
        },
        "e4": null,
        "r5": null,
        "e5": null,
        "r6": {
            "isArchived": false,
            "defaultBranchRef": {
                "target": {
                    "oid": "4444444444444444444444444444444444444444"
                }
            },
            "vulnerabilityAlerts": {
                "totalCount": 2,
                "pageInfo": {
                    "hasNextPage": false
                },
                "nodes": [
                    {
                        "number": 3,
                        "createdAt": "2026-11-26T15:45:00Z",
                        "vulnerableManifestPath": "go.mod",
                        "vulnerableRequirements": "= 0.30.0",
                        "dependencyScope": "RUNTIME",
                        "securityAdvisory": {
                            "ghsaId": "GHSA-2c7w-hx9m-q4vf",
                            "summary": "Excessive memory use in an HTTP/2 server",
                            "severity": "HIGH",
                            "permalink": "https://github.com/advisories/GHSA-2c7w-hx9m-q4vf",
                            "identifiers": [
                                {
                                    "type": "GHSA",
                                    "value": "GHSA-2c7w-hx9m-q4vf"
                                },
                                {
                                    "type": "CVE",
                                    "value": "CVE-2026-41234"
                                }
                            ]
                        },
                        "securityVulnerability": {
                            "vulnerableVersionRange": "< 0.31.0",
                            "package": {
                                "name": "golang.org/x/net",
                                "ecosystem": "GO"
                            },
                            "firstPatchedVersion": {
                                "identifier": "0.31.0"
                            }
                        },
                        "dependabotUpdate": null
                    },
                    null
                ]
            }
        },
        "e6": {
            "hasVulnerabilityAlertsEnabled": true
        },
        "r7": {
            "isArchived": false,
            "defaultBranchRef": {
                "target": {
                    "oid": "5555555555555555555555555555555555555555"
                }
            },
            "vulnerabilityAlerts": null
        },
        "e7": {
            "hasVulnerabilityAlertsEnabled": true
        },
        "rateLimit": {
            "cost": 1
        }
    },
    "errors": [
        {
            "type": "NOT_FOUND",
            "path": [
                "r2"
            ],
            "locations": [
                {
                    "line": 20,
                    "column": 3
                }
            ],
            "message": "Could not resolve to a Repository with the name 'acme-org/gone-repo'."
        },
        {
            "type": "NOT_FOUND",
            "path": [
                "e2"
            ],
            "locations": [
                {
                    "line": 23,
                    "column": 3
                }
            ],
            "message": "Could not resolve to a Repository with the name 'acme-org/gone-repo'."
        },
        {
            "type": "NOT_FOUND",
            "path": [
                "r0",
                "p2"
            ],
            "locations": [
                {
                    "line": 9,
                    "column": 5
                }
            ],
            "message": "Could not resolve to a PullRequest with the number of 404."
        },
        {
            "type": "FORBIDDEN",
            "path": [
                "r3",
                "vulnerabilityAlerts"
            ],
            "locations": [
                {
                    "line": 54,
                    "column": 3
                }
            ],
            "message": "Resource not accessible by personal access token"
        },
        {
            "type": "FORBIDDEN",
            "path": [
                "e4",
                "hasVulnerabilityAlertsEnabled"
            ],
            "locations": [
                {
                    "line": 31,
                    "column": 56
                }
            ],
            "message": "Resource not accessible by personal access token"
        },
        {
            "type": "FORBIDDEN",
            "path": [
                "r5"
            ],
            "locations": [
                {
                    "line": 32,
                    "column": 3
                }
            ],
            "message": "Resource protected by organization SAML enforcement. You must grant your Personal Access token access to this organization."
        },
        {
            "type": "FORBIDDEN",
            "path": [
                "e5"
            ],
            "locations": [
                {
                    "line": 35,
                    "column": 3
                }
            ],
            "message": "Resource protected by organization SAML enforcement. You must grant your Personal Access token access to this organization."
        },
        {
            "path": [
                "r6",
                "vulnerabilityAlerts",
                "nodes",
                1
            ],
            "locations": [
                {
                    "line": 54,
                    "column": 5
                }
            ],
            "message": "Something went wrong while executing your query. Please include the request ID when reporting this issue."
        },
        {
            "type": "INSUFFICIENT_SCOPES",
            "path": [
                "r7",
                "vulnerabilityAlerts"
            ],
            "locations": [
                {
                    "line": 54,
                    "column": 3
                }
            ],
            "message": "Your token has not been granted the required scopes to execute this query. The 'vulnerabilityAlerts' field requires one of the following scopes: ['repo'], but your token has only been granted the: ['read:org'] scopes. Please modify your token's scopes at: https://github.com/settings/tokens."
        }
    ]
}
`

// busyAlertsMarker stands in securityAlertsAnswer for octo-user/busy-repo's alerts on its
// first page, which busyAlerts writes, and busyCursorMarker for where its next page starts
// (BusyAlertsCursor).
const (
	busyAlertsMarker = "busy-alerts"
	busyCursorMarker = "busy-cursor"
)

// busyAlerts is n of octo-user/busy-repo's open alerts, numbered first on: one advisory,
// raised on each service's own go.mod of a repository that holds many.
func busyAlerts(first, n int) string {
	nodes := make([]string, 0, n)
	for i := range n {
		nodes = append(nodes, strings.TrimSpace(fmt.Sprintf(busyAlert, first+i, first-100+i)))
	}

	return strings.Join(nodes, ",\n                    ")
}

// busyAlert is one of busyAlerts', with its number and its service's number in place of its
// verbs.
const busyAlert = `
                    {
                        "number": %d,
                        "createdAt": "2026-11-25T10:30:00Z",
                        "vulnerableManifestPath": "services/svc-%02d/go.mod",
                        "vulnerableRequirements": "= 0.44.0",
                        "dependencyScope": "RUNTIME",
                        "securityAdvisory": {
                            "ghsaId": "GHSA-j9rf-3xq2-m7vh",
                            "summary": "Panic on a malformed key exchange message",
                            "severity": "MODERATE",
                            "permalink": "https://github.com/advisories/GHSA-j9rf-3xq2-m7vh",
                            "identifiers": [
                                {
                                    "type": "GHSA",
                                    "value": "GHSA-j9rf-3xq2-m7vh"
                                },
                                {
                                    "type": "CVE",
                                    "value": "CVE-2026-47007"
                                }
                            ]
                        },
                        "securityVulnerability": {
                            "vulnerableVersionRange": "< 0.45.0",
                            "package": {
                                "name": "golang.org/x/crypto",
                                "ecosystem": "GO"
                            },
                            "firstPatchedVersion": {
                                "identifier": "0.45.0"
                            }
                        },
                        "dependabotUpdate": null
                    }
`

// codeScanningAnswer is CodeScanningAnswer's text.
const codeScanningAnswer = `[
    {
        "number": 15,
        "created_at": "2026-11-26T07:45:12Z",
        "updated_at": "2026-11-26T07:45:12Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/code-scanning/alerts/15",
        "html_url": "https://github.com/acme-org/example-repo/security/code-scanning/15",
        "state": "open",
        "fixed_at": null,
        "dismissed_by": null,
        "dismissed_at": null,
        "dismissed_reason": null,
        "dismissed_comment": null,
        "rule": {
            "id": "GO-2026-4101",
            "severity": "warning",
            "description": "golang.org/x/net: excessive memory use in an HTTP/2 server",
            "name": "GO-2026-4101",
            "tags": [],
            "security_severity_level": null
        },
        "tool": {
            "name": "osv-scanner",
            "guid": null,
            "version": "2.2.4"
        },
        "most_recent_instance": {
            "ref": "refs/heads/master",
            "analysis_key": ".github/workflows/scan.yml:osv-scanner",
            "environment": "{}",
            "category": "osv-scanner",
            "state": "open",
            "commit_sha": "4444444444444444444444444444444444444444",
            "message": {
                "text": "Package golang.org/x/net@0.30.0 is vulnerable to GO-2026-4101."
            },
            "location": {
                "path": "go.mod",
                "start_line": 9,
                "end_line": 9,
                "start_column": 1,
                "end_column": 1
            },
            "classifications": []
        },
        "instances_url": "https://api.github.com/repos/acme-org/example-repo/code-scanning/alerts/15/instances"
    },
    {
        "number": 14,
        "created_at": "2026-11-24T16:02:11Z",
        "updated_at": "2026-11-25T08:40:00Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/code-scanning/alerts/14",
        "html_url": "https://github.com/acme-org/example-repo/security/code-scanning/14",
        "state": "open",
        "fixed_at": null,
        "dismissed_by": null,
        "dismissed_at": null,
        "dismissed_reason": null,
        "dismissed_comment": null,
        "rule": {
            "id": "go/clear-text-logging",
            "severity": "error",
            "description": "Clear-text logging of sensitive information",
            "name": "go/clear-text-logging",
            "tags": [
                "external/cwe/cwe-312",
                "security"
            ],
            "security_severity_level": "high"
        },
        "tool": {
            "name": "CodeQL",
            "guid": null,
            "version": "2.23.5"
        },
        "most_recent_instance": {
            "ref": "refs/heads/master",
            "analysis_key": ".github/workflows/codeql-analysis.yml:analyze",
            "environment": "{\"language\":\"go\"}",
            "category": "/language:go",
            "state": "open",
            "commit_sha": "5555555555555555555555555555555555555555",
            "message": {
                "text": "Sensitive data returned by an access to Password flows to a logging call."
            },
            "location": {
                "path": "internal/auth/login.go",
                "start_line": 42,
                "end_line": 44,
                "start_column": 3,
                "end_column": 41
            },
            "classifications": []
        },
        "instances_url": "https://api.github.com/repos/acme-org/example-repo/code-scanning/alerts/14/instances"
    }
]
`

// secretScanningAnswer is SecretScanningAnswer's text. Its first alert's secret is
// LeakedSecret, written in once, so a test can look for any part of it.
const secretScanningAnswer = `[
    {
        "number": 3,
        "created_at": "2026-11-26T11:20:00Z",
        "updated_at": "2026-11-26T11:21:05Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/3",
        "html_url": "https://github.com/acme-org/example-repo/security/secret-scanning/3",
        "locations_url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/3/locations",
        "state": "open",
        "secret_type": "github_personal_access_token",
        "secret_type_display_name": "GitHub Personal Access Token",
        "secret": "` + LeakedSecret + `",
        "validity": "active",
        "resolution": null,
        "resolved_at": null,
        "resolved_by": null,
        "resolution_comment": null,
        "push_protection_bypassed": true,
        "push_protection_bypassed_by": {
            "login": "octo-user",
            "id": 101,
            "type": "User",
            "html_url": "https://github.com/octo-user"
        },
        "push_protection_bypassed_at": "2026-11-26T11:19:30Z",
        "publicly_leaked": false,
        "multi_repo": false,
        "is_base64_encoded": false,
        "first_location_detected": {
            "path": "config/settings.yml",
            "start_line": 12,
            "end_line": 12,
            "start_column": 15,
            "end_column": 55,
            "blob_sha": "6666666666666666666666666666666666666666",
            "blob_url": "https://api.github.com/repos/acme-org/example-repo/git/blobs/6666666666666666666666666666666666666666",
            "commit_sha": "7777777777777777777777777777777777777777",
            "commit_url": "https://api.github.com/repos/acme-org/example-repo/git/commits/7777777777777777777777777777777777777777"
        },
        "has_more_locations": true
    },
    {
        "number": 2,
        "created_at": "2026-11-10T18:48:51Z",
        "updated_at": "2026-11-12T02:47:13Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/2",
        "html_url": "https://github.com/acme-org/example-repo/security/secret-scanning/2",
        "locations_url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/2/locations",
        "state": "open",
        "secret_type": "slack_incoming_webhook_url",
        "secret_type_display_name": "Slack Incoming Webhook URL",
        "validity": "inactive",
        "resolution": null,
        "resolved_at": null,
        "resolved_by": null,
        "resolution_comment": null,
        "push_protection_bypassed": false,
        "push_protection_bypassed_by": null,
        "push_protection_bypassed_at": null,
        "publicly_leaked": true,
        "multi_repo": true,
        "is_base64_encoded": false,
        "first_location_detected": {
            "issue_title_url": "https://api.github.com/repos/acme-org/example-repo/issues/31"
        },
        "has_more_locations": false
    }
]
`

// genericSecretScanningAnswer is GenericSecretScanningAnswer's text. Its first alert's
// secret is LeakedSecret, written in once, so a test can look for any part of it.
const genericSecretScanningAnswer = `[
    {
        "number": 5,
        "created_at": "2026-11-27T16:05:00Z",
        "updated_at": "2026-11-27T16:05:00Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/5",
        "html_url": "https://github.com/acme-org/example-repo/security/secret-scanning/5",
        "locations_url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/5/locations",
        "state": "open",
        "secret_type": "password",
        "secret_type_display_name": "Password",
        "secret": "` + LeakedSecret + `",
        "validity": "unknown",
        "resolution": null,
        "resolved_at": null,
        "resolved_by": null,
        "resolution_comment": null,
        "push_protection_bypassed": false,
        "push_protection_bypassed_by": null,
        "push_protection_bypassed_at": null,
        "publicly_leaked": false,
        "multi_repo": false,
        "is_base64_encoded": false,
        "first_location_detected": {
            "path": "deploy/docker-compose.yml",
            "start_line": 21,
            "end_line": 21,
            "start_column": 28,
            "end_column": 56,
            "blob_sha": "8888888888888888888888888888888888888888",
            "blob_url": "https://api.github.com/repos/acme-org/example-repo/git/blobs/8888888888888888888888888888888888888888",
            "commit_sha": "9999999999999999999999999999999999999999",
            "commit_url": "https://api.github.com/repos/acme-org/example-repo/git/commits/9999999999999999999999999999999999999999"
        },
        "has_more_locations": false
    },
    {
        "number": 4,
        "created_at": "2026-11-15T09:30:00Z",
        "updated_at": "2026-11-15T09:30:00Z",
        "url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/4",
        "html_url": "https://github.com/acme-org/example-repo/security/secret-scanning/4",
        "locations_url": "https://api.github.com/repos/acme-org/example-repo/secret-scanning/alerts/4/locations",
        "state": "open",
        "secret_type": "generic_high_entropy_secret",
        "secret_type_display_name": "High entropy secret",
        "validity": "unknown",
        "resolution": null,
        "resolved_at": null,
        "resolved_by": null,
        "resolution_comment": null,
        "push_protection_bypassed": false,
        "push_protection_bypassed_by": null,
        "push_protection_bypassed_at": null,
        "publicly_leaked": false,
        "multi_repo": false,
        "is_base64_encoded": false,
        "first_location_detected": {
            "path": "scripts/seed.json",
            "start_line": 3,
            "end_line": 3,
            "start_column": 15,
            "end_column": 79,
            "blob_sha": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            "blob_url": "https://api.github.com/repos/acme-org/example-repo/git/blobs/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            "commit_sha": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
            "commit_url": "https://api.github.com/repos/acme-org/example-repo/git/commits/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
        },
        "has_more_locations": true
    }
]
`
