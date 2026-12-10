import { describe, expect, it } from 'vitest'

import { brand } from '../generated/brand'
import { autopilotOff, settings } from '../test/fixtures'
import { notificationKinds } from './notifications'
import {
  hiddenOf,
  matchSettings,
  sectionGroups,
  sectionInfo,
  sectionOrder,
  settingsIndex,
  shownSection,
  type SettingsSection,
} from './settingsIndex'

// found is what a query finds: each matching section's count, in the sidebar's order.
function found(query: string): [SettingsSection, number][] {
  return [...(matchSettings(query)?.sections ?? new Map<SettingsSection, number>())]
}

describe('matchSettings', () => {
  it.each(['', '   ', '""'])('finds nothing to look for in %j', (query) => {
    expect(matchSettings(query)).toBeNull()
  })

  it.each([
    ['dark mode', 'appearance', 'Theme'],
    ['font', 'appearance', 'Text size'],
    ['zoom', 'appearance', 'Text size'],
    ['confetti', 'appearance', 'Celebrations'],
    ['inbox nil', 'appearance', 'Celebrations'],
    ['streak', 'appearance', 'Celebrations'],
    ['menu bar', 'notifications', 'Show in the menu bar'],
    ['force-push', 'snoozing', 'New commits'],
    ['iterm', 'launching', 'Terminal'],
    ['protect', 'worktrees', 'Protected branches'],
    ['clone root', 'repositories', 'Clone root'],
    ['new clones', 'repositories', 'Clone root'],
    ['external drive', 'repositories', 'Other repository locations'],
    ['scattered', 'repositories', 'Other repository locations'],
    ['dependabot', 'trust', 'Trusted bots and apps'],
    ['gitignore', 'files', 'Your patterns'],
    ['magex', 'integrations', 'mage-x'],
    ['git hooks', 'integrations', 'go-pre-commit'],
    ['passphrase', 'integrations', 'Runs in'],
    ['gh auth', 'account', 'GitHub account'],
    ['bug', 'about', 'Version'],
  ] as const)('finds %j by a keyword', (query, section, label) => {
    const match = matchSettings(query)

    expect(match?.sections.get(section)).toBeGreaterThan(0)
    expect(match?.isMatch(section, label)).toBe(true)
  })

  it('finds every setting of a section by its name, and counts them', () => {
    const match = matchSettings('appearance')

    expect(found('appearance')).toEqual([['appearance', 4]])
    expect(match?.matches).toBe(4)
    expect(match?.isMatch('appearance', 'Window size')).toBe(true)
    expect(match?.isMatch('appearance', 'Celebrations')).toBe(true)
  })

  it('counts across the sections, in the sidebar’s order', () => {
    const match = matchSettings('worktree')
    const sections = found('worktree').map(([section]) => section)

    expect(sections).toEqual(sectionOrder.filter((s) => sections.includes(s)))
    expect(sections).toEqual(['refreshing', 'launching', 'worktrees'])
    expect(match?.matches).toBe(1 + 1 + settingsIndex.worktrees.length)
  })

  it('needs every word, ignoring case and accents, and leaves out excluded ones', () => {
    expect(found('TEXT size')).toEqual([['appearance', 1]])
    expect(found('thème')).toEqual([['appearance', 1]])
    expect(found('size text')).toEqual([['appearance', 1]])
    expect(found('text size zoom')).toEqual([['appearance', 1]])
    expect(found('size -text')).toEqual([
      ['appearance', 1],
      ['cards', 1],
    ])
    expect(matchSettings('size -text')?.isMatch('appearance', 'Window size')).toBe(true)
  })

  it('matches a quoted phrase as a phrase', () => {
    expect(found('"size text"')).toEqual([])
    expect(matchSettings('"size text"')?.matches).toBe(0)
  })

  it('reads a key:value as words, since settings have no keys', () => {
    expect(found('read:project')).toEqual([['account', 1]])
  })

  it('finds a number only as written in a label', () => {
    expect(matchSettings('#3')?.matches).toBe(0)
  })

  it('says which rows match, section by section', () => {
    const match = matchSettings('reviews')

    expect(match?.isMatch('snoozing', 'Reviews')).toBe(true)
    expect(match?.isMatch('snoozing', 'New comments')).toBe(false)
    // A label no section of that name shows is no match.
    expect(match?.isMatch('notifications', 'Reviews')).toBe(false)
  })

  it('finds the notification kinds by their switches’ labels and their titles', () => {
    for (const kind of notificationKinds) {
      expect(matchSettings(kind.title)?.isMatch('notifications', kind.label)).toBe(true)
    }
  })

  it('finds Autopilot’s switches by Autopilot’s name', () => {
    const match = matchSettings('Autopilot banner')

    for (const kind of notificationKinds.filter((k) => k.autopilot === true)) {
      expect(match?.isMatch('notifications', kind.label)).toBe(true)
    }

    expect(match?.isMatch('notifications', 'Review requests')).toBe(false)
  })

  it('finds the Security tab’s switches by its alerts, only while it is on', () => {
    const on = hiddenOf(settings({ security: { enabled: true, sweepInterval: 1800, genericSecrets: true } }))
    const match = matchSettings('security banner', on)

    for (const kind of notificationKinds.filter((k) => k.security === true)) {
      expect(match?.isMatch('notifications', kind.label)).toBe(true)
    }

    expect(on.security).toBe(false)
    expect(matchSettings('leaked secret', hiddenOf(settings()))?.isMatch('notifications', 'New leaked secrets')).toBe(
      false,
    )
  })

  it('finds the Security section’s settings, after Autopilot’s, only while Security alerts (beta) is on', () => {
    const on = hiddenOf(settings({ security: { enabled: true, sweepInterval: 1800, genericSecrets: true } }))
    const off = hiddenOf(settings())

    expect(sectionGroups.find((group) => group.heading === 'Security')?.sections).toEqual(['security'])
    expect(shownSection('security', on)).toBe(true)
    expect(shownSection('security', off)).toBe(false)
    expect(matchSettings('generic secrets', on)?.isMatch('security', 'Generic secrets')).toBe(true)
    expect(matchSettings('generic secrets', on)?.sections.has('labs'), 'no longer in Labs').toBe(false)
    expect(matchSettings('Dependabot interval', on)?.isMatch('security', 'Check every')).toBe(true)
    expect(matchSettings('Dependabot interval', on)?.sections.has('refreshing'), 'nor in Refreshing').toBe(false)
    expect(matchSettings('hidden warnings', on)?.isMatch('security', 'What it couldn’t read')).toBe(true)
    expect(matchSettings('gh auth refresh', on)?.isMatch('security', 'Last sweep')).toBe(true)
    expect(matchSettings('generic secrets', off)?.matches).toBe(0)
  })

  it('finds the prompt for each situation a pull request can be in, in Launching', () => {
    const labels = [
      'Prompt when checks fail',
      'Prompt when it has conflicts',
      'Prompt when changes are requested',
      'Prompt when you’re asked to review',
      'Prompt when you’re asked to review again',
    ]

    expect(settingsIndex.launching.map((e) => e.label)).toEqual(expect.arrayContaining(labels))

    const match = matchSettings('situation prompt')

    expect(found('situation prompt')).toEqual([['launching', 5]])

    for (const label of labels) {
      expect(match?.isMatch('launching', label)).toBe(true)
    }

    expect(matchSettings('Re-review')?.isMatch('launching', 'Prompt when you’re asked to review again')).toBe(true)
    expect(matchSettings('fix instead of review')?.isMatch('launching', 'Prompt when you’re asked to review')).toBe(
      true,
    )
  })

  it('finds the product by name in About', () => {
    expect(matchSettings(brand.name)?.isMatch('about', 'Version')).toBe(true)
  })

  it('finds every tool the app runs, the scripts, and where runs go, by the section’s name, after Worktrees and before Labs', () => {
    const match = matchSettings('integrations')

    expect(found('integrations')).toEqual([['integrations', 5]])
    expect(match?.isMatch('integrations', 'mage-x')).toBe(true)
    expect(match?.isMatch('integrations', 'go-pre-commit')).toBe(true)
    expect(match?.isMatch('integrations', 'Scripts')).toBe(true)
    expect(found('tasks.json')).toEqual([['integrations', 1]])
    expect(match?.isMatch('integrations', 'Runs in')).toBe(true)
    expect(match?.isMatch('integrations', 'Offer a release after you merge a pull request')).toBe(true)
    expect(sectionOrder.indexOf('integrations')).toBe(sectionOrder.indexOf('worktrees') + 1)
    expect(sectionOrder.indexOf('labs')).toBe(sectionOrder.indexOf('integrations') + 1)
    expect(sectionOrder.indexOf('backup')).toBe(sectionOrder.indexOf('labs') + 1)
    expect(sectionInfo.integrations.description).toBe(
      `Tools ${brand.name} runs for you: mage-x releases, go-pre-commit hooks, and scripts.`,
    )
  })

  it('finds backing up and restoring the setup by what it does, right before About', () => {
    expect(found('backup')).toEqual([['backup', 3]])
    expect(matchSettings('back up')?.isMatch('backup', 'Back up your setup')).toBe(true)
    expect(matchSettings('another mac')?.sections.get('backup')).toBe(2)
    expect(matchSettings('import')?.isMatch('backup', 'Restore from a backup')).toBe(true)
    expect(matchSettings('script trust')?.isMatch('backup', 'What a backup never holds')).toBe(true)
    expect(sectionOrder.indexOf('about')).toBe(sectionOrder.indexOf('backup') + 1)
    expect(sectionInfo.backup.label).toBe('Back up and restore')
  })

  it('finds Autopilot (beta) and Security alerts (beta) in Labs, which say what they are for', () => {
    expect(found('beta')).toEqual([['labs', 2]])
    expect(matchSettings('Dependabot')?.isMatch('labs', 'Security alerts (beta)')).toBe(true)
    expect(matchSettings('experimental')?.isMatch('labs', 'Autopilot (beta)')).toBe(true)
    expect(sectionInfo.labs.label).toBe('Labs')
    expect(sectionInfo.labs.description).toContain(brand.name)
  })

  it('finds none of Autopilot’s settings but its switch in Labs while Autopilot is off', () => {
    const off = hiddenOf(autopilotOff())

    expect(off).toEqual({ autopilot: true, security: true, pane: true })
    expect(hiddenOf(null), 'while the settings load').toEqual({ autopilot: true, security: true, pane: true })
    expect(hiddenOf(settings())).toEqual({ autopilot: false, security: true, pane: true })
    expect(shownSection('autopilot', off)).toBe(false)
    expect(shownSection('labs', off)).toBe(true)

    const match = matchSettings('autopilot', off)

    expect(match?.sections.has('autopilot')).toBe(false)
    expect(match?.sections.has('notifications'), 'nor its banner switches').toBe(false)
    expect(match?.sections.get('labs')).toBe(1)
    expect(matchSettings('routine alerts', off)?.matches).toBe(0)
    expect(matchSettings('routine alerts')?.isMatch('notifications', 'Routine alerts'), 'on, they are found').toBe(true)
  })

  it('finds Pane’s settings in Launching only while Pane is the terminal', () => {
    const pane = hiddenOf(settings({ terminal: 'pane' }))
    const iterm = hiddenOf(settings())

    expect(pane.pane).toBe(false)
    expect(matchSettings('Co-Authored-By', pane)?.isMatch('launching', 'Pane’s commit attribution and footer')).toBe(
      true,
    )
    expect(matchSettings('Hooks runs', pane)?.isMatch('launching', 'Runs open in')).toBe(true)
    expect(matchSettings('Co-Authored-By', iterm)?.matches).toBe(0)
    expect(matchSettings('Pane', iterm)?.isMatch('launching', 'Terminal'), 'the terminal row still names it').toBe(true)
    expect(matchSettings('Pane', iterm)?.isMatch('launching', 'Add clones to Pane')).toBe(false)
  })

  it('finds Autopilot’s settings by the section’s name, in a group of its own between Inbox and Agents', () => {
    const match = matchSettings('autopilot')

    expect(match?.sections.get('autopilot')).toBe(settingsIndex.autopilot.length)
    expect(match?.isMatch('autopilot', 'Pause Autopilot')).toBe(true)
    expect(match?.isMatch('autopilot', 'Last checked')).toBe(true)
    expect(sectionInfo.autopilot.label).toBe('Autopilot')
    expect(sectionGroups.map((group) => group.heading)).toEqual([
      '',
      'Inbox',
      'Autopilot',
      'Security',
      'Agents',
      'Tools',
      '',
    ])
    expect(sectionGroups.find((group) => group.heading === 'Autopilot')?.sections).toEqual(['autopilot'])
    expect(sectionInfo.backup.description).toMatch(/your Autopilot routines/)
  })

  it.each([
    ['pause', 'Pause Autopilot'],
    ['dry run', 'New routines start in'],
    ['ask first', 'New routines start in'],
    ['parallel', 'Agents at once'],
    ['dollars', 'Daily cap'],
    ['tokens', 'Daily cap'],
    ['bypass', 'Let routines merge your own pull requests past the rules'],
    ['past the rules', 'Merging'],
    ['caffeinate', 'Keep the Mac awake while agents work'],
    ['outage', 'Hold agent starts while their provider reports an outage'],
    ['catch up', 'Ask before catching up after'],
    ['retention', 'History kept'],
    ['logs', 'Run logs kept'],
    ['clear history', 'Clear history'],
    ['heartbeat', 'Last checked'],
    ['engine', 'Last checked'],
    ['describe it', 'Claude Code'],
    ['describe it', 'Describe it’s agent'],
    ['effort', 'Describe it’s agent'],
    ['plugin', `Use ${brand.name} in your own Claude Code`],
    ['uninstall', `Use ${brand.name} in your own Claude Code`],
    ['mcp', `Use ${brand.name} in your own Claude Code`],
  ] as const)('finds the Autopilot setting %j looks for', (query, label) => {
    expect(matchSettings(query)?.isMatch('autopilot', label)).toBe(true)
  })

  it('finds the Claude Code Describe it runs, and its plugin, in Autopilot’s section, after its history', () => {
    const labels = settingsIndex.autopilot.map((e) => e.label)
    const plugin = `Use ${brand.name} in your own Claude Code`

    expect(labels.slice(labels.indexOf('Stop all') + 1, labels.indexOf('This Mac'))).toEqual([
      'Claude Code',
      'Describe it’s agent',
      plugin,
    ])
    expect(matchSettings('plugin')?.sections.get('autopilot')).toBe(1)
    expect(matchSettings('plugin', hiddenOf(autopilotOff()))?.matches).toBe(0)
    expect(sectionInfo.autopilot.description).toContain('the Claude Code that Describe it runs')
  })

  it('finds the GitHub notification settings by the section’s name, right after Notifications', () => {
    const match = matchSettings('github notifications')

    expect(match?.sections.get('github')).toBe(settingsIndex.github.length)
    expect(match?.isMatch('github', 'Read my GitHub notifications')).toBe(true)
    expect(match?.isMatch('github', 'You approve or request changes on a pull request')).toBe(true)
    expect(sectionOrder.indexOf('github')).toBe(sectionOrder.indexOf('notifications') + 1)
    expect(sectionInfo.github.label).toBe('GitHub notifications')
  })

  it.each([
    ['mark done', 'What clearing does'],
    ['inbox zero', 'Clear them automatically'],
    ['watching', 'Include repositories you only watch'],
    ['dependabot', 'Count bot activity after it closes as seen'],
    ['unassign', 'You unassign yourself or remove yourself as reviewer'],
    ['merged', 'A pull request is merged'],
  ] as const)('finds the GitHub notification setting %j looks for', (query, label) => {
    expect(matchSettings(query)?.isMatch('github', label)).toBe(true)
  })

  it('finds the service status settings by the section’s name, right after Refreshing', () => {
    const match = matchSettings('service status')

    expect(match?.sections.get('status')).toBe(settingsIndex.status.length)
    expect(match?.isMatch('status', 'Check every')).toBe(true)
    expect(match?.isMatch('status', 'Claude status page')).toBe(true)
    expect(match?.isMatch('refreshing', 'Inbox')).toBe(false)
    expect(sectionOrder.indexOf('status')).toBe(sectionOrder.indexOf('refreshing') + 1)
    expect(sectionInfo.status.label).toBe('Service status')
  })

  it('finds a status page’s card by its provider, and the parts it lists', () => {
    expect(matchSettings('codex')?.isMatch('status', 'OpenAI status page')).toBe(true)
    expect(matchSettings('codex')?.isMatch('status', 'GitHub status page')).toBe(false)
    expect(matchSettings('pull requests')?.isMatch('status', 'GitHub status page')).toBe(true)
    expect(matchSettings('anthropic')?.isMatch('status', 'Claude status page')).toBe(true)
    expect(matchSettings('outage')?.isMatch('status', 'Check every')).toBe(true)
    expect(matchSettings('githubstatus')?.isMatch('refreshing', 'GitHub notifications')).toBe(false)
  })

  it('finds a template’s rows by the agent each names', () => {
    const codex = matchSettings('codex')

    expect(codex?.sections.get('launching')).toBe(5)
    expect(codex?.isMatch('launching', 'Codex profile')).toBe(true)
    expect(codex?.isMatch('launching', 'Use an API key for Codex when one is set')).toBe(true)
    expect(codex?.isMatch('launching', 'Use an API key for Claude Code when one is set')).toBe(false)
    expect(codex?.isMatch('launching', 'Claude profile')).toBe(false)
    expect(codex?.isMatch('launching', 'Set Codex’s effort at launch')).toBe(true)
    expect(codex?.isMatch('profiles', 'Codex profiles')).toBe(true)
    expect(codex?.isMatch('profiles', 'Claude profiles')).toBe(false)
  })

  it('finds a template’s rows by the other words for the agent each names', () => {
    const home = matchSettings('codex_home')

    expect(home?.sections.get('profiles')).toBe(1)
    expect(home?.isMatch('profiles', 'Codex profiles')).toBe(true)
    expect(home?.isMatch('profiles', 'Claude profiles')).toBe(false)
    expect(matchSettings('claude code')?.isMatch('launching', 'Claude profile')).toBe(true)
    expect(matchSettings('claude code')?.isMatch('launching', 'Codex profile')).toBe(false)
  })

  it('finds a template’s rows by its own words', () => {
    const match = matchSettings('default profile')

    expect(match?.isMatch('launching', 'Codex profile')).toBe(true)
    expect(match?.isMatch('launching', 'Claude profile')).toBe(true)
    // A label the template's pattern does not take is not one of its rows.
    expect(match?.isMatch('launching', 'Default agent')).toBe(false)
  })

  it('gives every section a heading, and an order that holds each once', () => {
    expect(sectionOrder).toEqual(sectionGroups.flatMap((group) => group.sections))
    expect(new Set(sectionOrder).size).toBe(sectionOrder.length)
    expect(Object.keys(sectionInfo).sort()).toEqual([...sectionOrder].sort())
    expect(Object.keys(settingsIndex).sort()).toEqual([...sectionOrder].sort())
  })
})
