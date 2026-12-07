import type {
  AlertDefaults,
  DefaultSlot,
  Prompt,
  PromptAlertKind,
  PromptVariable,
  SecurityCard,
  SecurityView,
} from '../platform'

// alertKinds are the kinds of security alert a prompt for security alerts covers, in the
// order the Security tab lists them.
export const alertKinds: readonly PromptAlertKind[] = ['dependabot', 'code-scanning', 'secret-scanning']

// AlertKindInfo is how the window names a kind of security alert, and where its default
// prompt is kept: label alone, plural in a sentence, the library's default slot, and the
// field of the library's alert defaults.
export interface AlertKindInfo {
  label: string
  plural: string
  slot: DefaultSlot
  field: keyof AlertDefaults
}

export const alertKindInfo: Readonly<Record<PromptAlertKind, AlertKindInfo>> = {
  dependabot: { label: 'Dependabot', plural: 'Dependabot alerts', slot: 'alert_dependabot', field: 'dependabot' },
  'code-scanning': {
    label: 'Code scanning',
    plural: 'code scanning alerts',
    slot: 'alert_code_scanning',
    field: 'codeScanning',
  },
  'secret-scanning': {
    label: 'Leaked secrets',
    plural: 'leaked secrets',
    slot: 'alert_secret_scanning',
    field: 'secretScanning',
  },
}

// alertKindOfSlot is the kind of alert whose default prompt slot is, or null for any other
// slot.
export function alertKindOfSlot(slot: DefaultSlot): PromptAlertKind | null {
  return alertKinds.find((kind) => alertKindInfo[kind].slot === slot) ?? null
}

// coversAlert reports a prompt for security alerts that covers kind: never a reply, nor a
// prompt for items or repositories.
export function coversAlert(p: Pick<Prompt, 'purpose' | 'appliesTo' | 'alertKinds'>, kind: PromptAlertKind): boolean {
  return p.purpose !== 'reply' && p.appliesTo === 'alert' && p.alertKinds.includes(kind)
}

// alertKindsText names kinds in a sentence, as in "Dependabot alerts and leaked secrets".
export function alertKindsText(kinds: readonly PromptAlertKind[]): string {
  const words = alertKinds.filter((k) => kinds.includes(k)).map((k) => alertKindInfo[k].plural)

  if (words.length <= 1) {
    return words[0] ?? ''
  }

  return `${words.slice(0, -1).join(', ')}${words.length > 2 ? ',' : ''} and ${words.at(-1) ?? ''}`
}

// AlertChoice is one open security alert a prompt for alerts can be previewed with: its
// key, as the Security tab names it, and how the preview's list names it.
export interface AlertChoice {
  key: string
  kind: PromptAlertKind
  label: string
}

// cardKind is the kind of alert a Security card holds, as a prompt names it: the two
// packages name the kinds alike.
function cardKind(card: SecurityCard): PromptAlertKind {
  return card.kind
}

// alertTitle names an alert by its card, card's title, and, on a package's card, its own
// advisory's one line, ghsa's: "golang.org/x/net: Excessive memory use in an HTTP/2 server".
function alertTitle(card: SecurityCard, ghsa: string): string {
  const summary = card.package?.advisories.find((a) => a.ghsa === ghsa)?.summary ?? ''

  return summary === '' ? card.title : `${card.title}: ${summary}`
}

// alertChoices are the open alerts of view, every card's whatever the user's triage put it
// aside as, of the kinds of alert kinds names, each by its repository, number, and card (and
// its own advisory, alertTitle): the alerts a prompt for alerts covering kinds can be
// previewed with.
export function alertChoices(view: SecurityView | null, kinds: readonly PromptAlertKind[]): AlertChoice[] {
  if (view === null || !view.enabled) {
    return []
  }

  return [...view.open, ...view.snoozed, ...view.dismissed]
    .filter((card) => kinds.includes(cardKind(card)))
    .flatMap((card) =>
      card.rows.flatMap((row) =>
        row.alerts.map((a) => ({
          key: a.key,
          kind: cardKind(card),
          label: `${row.name} #${String(a.number)} · ${alertTitle(card, a.ghsa)}`,
        })),
      ),
    )
}

// variableHasNoValue reports a variable a prompt for alerts covering kinds never sees set:
// an item's, and an alert's that none of the kinds has.
export function variableHasNoValue(v: PromptVariable, kinds: readonly PromptAlertKind[]): boolean {
  return v.itemOnly || (v.alertOnly && !kinds.some((k) => v.alertKinds.includes(k)))
}
