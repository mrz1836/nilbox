# What leaves the Mac

[Docs](../README.md) › [Development](../README.md#development) · See also: [`internal/budget` and `internal/github`](../architecture/budget-and-github/README.md), [`internal/update`](../architecture/update.md), [`internal/describeit`](../architecture/describeit.md), [`internal/pane`](../architecture/pane.md)

Every place the app sends anything, and what each one gets. A change that adds a host, or gives one
of these more, belongs here in the same change.

Nilbox never sends a user's GitHub data, preferences, triage state, or caches anywhere except
GitHub's own API. Beside it:

- **Installing a tool** downloads its public release from GitHub's release download hosts
  (`github.DefaultDownloadHosts`), which get only the request for that file: no token, and nothing
  of the user's.
- **The status pages** of the services it depends on (`internal/svcstatus`: GitHub's, Claude's, and
  OpenAI's, unless the user turns the check or a page off): each one's summary is read from its host
  in `github.DefaultStatusHosts`, which likewise gets only that request.
- **An update of the app itself** (`internal/update`, in a release build alone: a build from source
  never checks, and a rehearsal reads a local folder) makes two GETs to GitHub's release download
  hosts, the latest release's manifest and, when it is newer, its zip, with no token and nothing of
  the user's, and spends no API budget.
- **Describe it** (`internal/describeit`), when the user uses it, is the one exception: Claude Code
  reads their words, their Autopilot setup, and their inbox's names, never an item's text or code,
  and sends them only to Anthropic.
- **Pane** (`internal/pane`), a local app, when it is the chosen terminal, is told the repository
  names, item numbers, prompt names, folders, the launch script's path, and pane and tab titles of
  the launches it hosts, and with **Show the item beside the agent** the item's URL; never an item's
  text, a prompt, or a token.
