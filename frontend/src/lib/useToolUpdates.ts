import { startTransition, useState } from 'react'

import {
  hideToolUpdate,
  updateIntegration,
  type IntegrationID,
  type IntegrationTool,
  type Settings,
  type ToolUpdateHidden,
} from '../platform'
import { attempt, logFailure, start } from './call'
import { installProgressText } from './tools'
import type { IntegrationsState } from './useIntegrations'
import { useClock, useNowAs } from './useNow'

// hideForMs is how long × hides a tool's update notice: a day, as the backend stores it
// (integrationprefs.HideUpdateFor), and as the app's own update banner's Later hides it.
const hideForMs = 24 * 60 * 60 * 1000

// saidIds start the ids of what the notice says in a toast, far from every other toast's.
const saidIds = 2 ** 40

// ToolUpdateRow is one tool's line in the update notice: its newer release offered, with
// Update, or named with why it can't update here; its update under way; or why it failed.
export type ToolUpdateRow =
  | { kind: 'offer'; tool: IntegrationTool }
  | { kind: 'blocked'; tool: IntegrationTool }
  | { kind: 'working'; tool: IntegrationTool; text: string; progress: number | null }
  | { kind: 'failed'; tool: IntegrationTool; message: string }

// ToolUpdateSaid is what an update the notice started did, for the window's toast.
export interface ToolUpdateSaid {
  id: number
  text: string
  tone: 'success' | 'normal'
}

export interface ToolUpdates {
  // rows are the tools the notice shows, in the integrations' order.
  rows: ToolUpdateRow[]
  // asking is the tool whose copy the app didn't install, while the dialog asks whether to
  // replace it, or null.
  asking: IntegrationTool | null
  // update updates a tool to its latest release at once, or, for a copy the app didn't
  // install that doesn't update itself, asks first.
  update: (id: IntegrationID) => void
  // confirmed and cancel answer the dialog.
  confirmed: () => void
  cancel: () => void
  // hide hides a tool's notice for a day, for the version it names.
  hide: (id: IntegrationID) => void
  // toast is what the last update did, until closeToast.
  toast: ToolUpdateSaid | null
  closeToast: () => void
}

// Hides are the tools' hidden notices, by tool.
type Hides = Partial<Record<IntegrationID, ToolUpdateHidden>>

// without is record without id's entry.
function without<T>(record: Partial<Record<IntegrationID, T>>, id: IntegrationID): Partial<Record<IntegrationID, T>> {
  return Object.fromEntries(Object.entries(record).filter(([key]) => key !== id))
}

// hidesNow reports whether hide covers tool's latest release at now.
function hidesNow(hide: ToolUpdateHidden | undefined, tool: IntegrationTool, now: Date): boolean {
  return (
    hide !== undefined &&
    tool.latest.version !== '' &&
    hide.version === tool.latest.version &&
    Date.parse(hide.until) > now.getTime()
  )
}

// selfDirect reports whether a tool's update needs no question: the tool runs its own
// updater, or the copy is one the app installed. Any other copy is replaced only after the
// user says so.
function selfDirect(tool: IntegrationTool): boolean {
  return tool.install.updater !== '' || !tool.install.foreign
}

// workingOf is a tool's update under way: how far the install or the tool's own updater
// has got, once the tools say, else the update named; and a download's percentage.
function workingOf(tool: IntegrationTool): ToolUpdateRow {
  const { progress } = tool

  return {
    kind: 'working',
    tool,
    text:
      progress.step === ''
        ? `Updating ${tool.name} to ${tool.latest.version}…`
        : installProgressText(progress, tool.binary),
    progress:
      progress.step === 'downloading' && progress.total > 0
        ? Math.min(100, Math.round((progress.done / progress.total) * 100))
        : null,
  }
}

// useToolUpdates is the notice of the tools' newer releases, from the daily check the
// integrations already make, so it asks GitHub nothing: a row for each tool that is on and
// whose latest release is newer than its copy, unless the user hid that version less than
// a day ago, with nothing until the settings have loaded. Update updates a copy that
// updates itself or that the app installed at once, and asks first for any other; its row
// says how far it has got, and once it is done the tools as it left them show, so the row
// goes, and a toast says what it did. A tool's own updater is followed until its run ends
// and the tool was looked for again. A failure stays on the row, with a way to try again,
// until the row is hidden or the update is tried again. Hide hides the row at once and
// stores it through the settings, which saveSettings receives; a store that fails only
// means the row shows again at the next start.
export function useToolUpdates(
  integrations: IntegrationsState,
  settings: Settings | null,
  saveSettings: (next: Settings) => void,
): ToolUpdates {
  const clock = useClock()
  const tools = integrations.tools?.tools ?? []
  // pending are the tools whose update call is under way.
  const [pending, setPending] = useState<Partial<Record<IntegrationID, true>>>({})
  // followed are the runs of the tools' own updaters the notice started, by tool.
  const [followed, setFollowed] = useState<Partial<Record<IntegrationID, number>>>({})
  // failed is why each tool's last update failed.
  const [failed, setFailed] = useState<Partial<Record<IntegrationID, string>>>({})
  // hiddenHere are the hides made in this window, which hide a row before the stored
  // settings come back, and still when storing them failed.
  const [hiddenHere, setHiddenHere] = useState<Hides>({})
  const [asking, setAsking] = useState<IntegrationID | null>(null)
  const [said, setSaid] = useState<{ seq: number; toast: ToolUpdateSaid | null }>({ seq: 0, toast: null })
  const stored: Hides = settings?.integrations.updateHidden ?? {}

  // hidden are the tools whose notice is hidden now, as one string, so the clock's ticks
  // render the window again only when a hide lifts.
  const hidden = useNowAs((now) =>
    tools
      .filter((tool) => hidesNow(stored[tool.id], tool, now) || hidesNow(hiddenHere[tool.id], tool, now))
      .map((tool) => tool.id)
      .join(' '),
  ).split(' ')

  const say = (text: string, tone: ToolUpdateSaid['tone']) => {
    setSaid((was) => ({ seq: was.seq + 1, toast: { id: saidIds + was.seq + 1, text, tone } }))
  }

  // A followed run ends once the tools say what it did, after the tool was looked for
  // again: a failure stays on its row, and anything else is said. A newer run of the same
  // updater, which the settings card started, takes over: the card follows that one.
  for (const tool of tools) {
    const run = followed[tool.id]
    const { selfUpdate } = tool

    if (run === undefined) {
      continue
    }

    if (selfUpdate.run === run && !selfUpdate.running && selfUpdate.message !== '') {
      setFollowed((was) => without(was, tool.id))

      if (selfUpdate.failed) {
        setFailed((was) => ({ ...was, [tool.id]: selfUpdate.message }))
      } else {
        say(selfUpdate.message, selfUpdate.updated ? 'success' : 'normal')
      }
    } else if (selfUpdate.run !== 0 && selfUpdate.run !== run) {
      setFollowed((was) => without(was, tool.id))
    }
  }

  // run updates tool now: the tools as it left them show at once, and what it did is said,
  // unless the tool's own updater runs, whose run is followed instead.
  const run = async (tool: IntegrationTool) => {
    const { id } = tool

    setFailed((was) => without(was, id))
    setPending((was) => ({ ...was, [id]: true }))

    const result = await attempt(start(() => updateIntegration(id)))

    startTransition(() => {
      setPending((was) => without(was, id))

      if (!result.ok) {
        setFailed((was) => ({ ...was, [id]: result.error }))

        return
      }

      const done = result.data

      integrations.replace(done.tools)

      if (done.run !== 0) {
        setFollowed((was) => ({ ...was, [id]: done.run }))
      } else if (done.message !== '') {
        say(done.message, 'success')
      }
    })
  }

  const find = (id: IntegrationID | null) => tools.find((tool) => tool.id === id) ?? null

  const rows: ToolUpdateRow[] = []

  for (const tool of settings === null ? [] : tools) {
    const message = failed[tool.id]

    if (pending[tool.id] === true || followed[tool.id] !== undefined) {
      rows.push(workingOf(tool))
    } else if (!tool.on || tool.state !== 'update' || hidden.includes(tool.id)) {
      continue
    } else if (message !== undefined) {
      rows.push({ kind: 'failed', tool, message })
    } else {
      rows.push({ kind: tool.install.blocked === '' ? 'offer' : 'blocked', tool })
    }
  }

  return {
    rows,
    asking: find(asking),
    update: (id) => {
      const tool = find(id)

      if (tool === null || pending[id] === true || followed[id] !== undefined) {
        return
      }

      if (selfDirect(tool)) {
        void run(tool)
      } else {
        setAsking(id)
      }
    },
    confirmed: () => {
      const tool = find(asking)

      setAsking(null)

      if (tool !== null) {
        void run(tool)
      }
    },
    cancel: () => {
      setAsking(null)
    },
    hide: (id) => {
      const tool = find(id)

      if (tool === null || tool.latest.version === '') {
        return
      }

      const { version } = tool.latest
      const until = new Date(clock.read().getTime() + hideForMs).toISOString()

      setHiddenHere((was) => ({ ...was, [id]: { version, until } }))
      setFailed((was) => without(was, id))
      logFailure(hideToolUpdate(id, version), `could not hide the notice of ${tool.name} ${version}:`, saveSettings)
    },
    toast: said.toast,
    closeToast: () => {
      setSaid((was) => ({ ...was, toast: null }))
    },
  }
}
