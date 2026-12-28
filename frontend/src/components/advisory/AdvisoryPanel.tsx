import { useId, useState } from 'react'

import { advisoryOver, advisoryState } from '../../lib/advisories'
import { counted } from '../../lib/format'
import { severityLabels, severityTones } from '../../lib/security'
import { formatAgo } from '../../lib/time'
import { useAdvisory } from '../../lib/useAdvisory'
import { useMutation } from '../../lib/useMutation'
import { useQuery } from '../../lib/useQuery'
import {
  actOnAdvisory,
  foundForkClones,
  offerReleaseOf,
  openExternal,
  type Advisory,
  type AdvisoryPackage,
  type AdvisoryStep,
  type AfterMerge,
} from '../../platform'
import { ToneChip } from '../card/CardParts'
import { ConfirmDialog } from '../ConfirmDialog'
import { buttonClass, captionClass, ErrorText, fieldClass, primaryButtonClass, quietButtonClass } from '../controls'
import { CheckIcon, ExternalIcon, RefreshIcon } from '../icons'
import { Markdown } from '../Markdown'
import { PostConfirmDialog } from '../PostConfirmDialog'
import { RelativeTime } from '../RelativeTime'
import { ForkClonesDialog } from './ForkClonesDialog'
import { PublishDialog } from './PublishDialog'
import { VersionsForm } from './VersionsForm'

// The security advisory a pull request on its private fork fixes: how bad it is, where it
// stands, the steps left, and what can be done about it here. The review sheet shows it
// beside the pull request, and AdvisoryDialog on its own, once the pull request merged.

// StepRow is one step: done with a tick, the one to do now standing out with what it takes,
// and one still to come quiet.
function StepRow({ step }: { step: AdvisoryStep }) {
  const now = step.state === 'now'
  const done = step.state === 'done'

  return (
    <li aria-current={now ? 'step' : undefined} className="flex gap-2">
      <span
        aria-hidden="true"
        className={`mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border ${
          done ? 'border-success/45 text-success' : now ? 'border-accent bg-accent/14' : 'border-border'
        }`}
      >
        {done && <CheckIcon className="size-3" />}
      </span>
      <div className="min-w-0">
        <p className={now ? 'font-semibold text-text' : 'text-muted'}>
          {step.label}
          {done && <span className="sr-only"> (done)</span>}
        </p>
        {now && <p className="text-muted">{step.detail}</p>}
        {step.caution !== '' && <p className="text-warning">{step.caution}</p>}
      </div>
    </li>
  )
}

// Affected lists the packages the advisory affects: the versions, and the first one fixed.
function Affected({ advisory }: { advisory: Advisory }) {
  return (
    <ul aria-label="Affected packages" className="space-y-1">
      {advisory.packages.map((p) => (
        <li key={`${p.ecosystem}:${p.name}:${p.range}`}>
          <span className="font-mono break-all text-text">{p.name}</span>{' '}
          <span className="text-muted">
            <span className="whitespace-nowrap">{p.range === '' ? 'versions not set' : p.range}</span> ·{' '}
            {p.patched === '' ? 'no fixed version yet' : `fixed in ${p.patched}`}
          </span>
        </li>
      ))}
    </ul>
  )
}

// FullText folds the advisory's own text, all everyone reads once it is published, and says
// what of it is changed on GitHub: the panel sets its versions alone. One that is over has
// nothing left to change.
function FullText({ advisory, over }: { advisory: Advisory; over: boolean }) {
  return (
    <div className="space-y-1.5">
      {advisory.description.trim() !== '' && (
        <details>
          <summary className="cursor-default text-muted select-none">Read the whole advisory</summary>
          <div className="mt-2 max-h-96 overflow-y-auto rounded-md border border-border bg-raised p-3">
            <Markdown text={advisory.description} />
          </div>
        </details>
      )}
      {!over && (
        <p className="text-muted">
          Change its title, text, severity, or credits, or request a CVE, on GitHub. Only its versions are set here.
        </p>
      )}
    </div>
  )
}

// Comments folds the advisory's comments under their count.
function Comments({ advisory }: { advisory: Advisory }) {
  if (advisory.comments.length === 0) {
    return null
  }

  return (
    <details>
      <summary className="cursor-default text-muted select-none">
        {counted(advisory.comments.length, 'comment', 'comments')} on the advisory
      </summary>
      <ul className="mt-2 space-y-3">
        {advisory.comments.map((c) => (
          <li key={c.id}>
            <p className="text-muted">
              <span className="font-medium text-text">{c.author === '' ? 'Someone' : c.author}</span>
              {c.at !== '' && (
                <>
                  {' · '}
                  <RelativeTime iso={c.at} show={formatAgo} />
                </>
              )}
            </p>
            <Markdown text={c.body} />
          </li>
        ))}
      </ul>
    </details>
  )
}

// PanelAction is what the panel does on GitHub.
type PanelAction = 'accept' | 'comment' | 'versions' | 'publish'

export interface AdvisoryPanelProps {
  // fork is the private fork, "owner/name", ghsa the advisory's ID, and url its page, which
  // show before the advisory is read, and all there is when it can't be.
  fork: string
  ghsa: string
  url: string
  // standing is where the pull request it is shown with stands, or '' on its own.
  standing?: string
  // confirmPosts is Settings → Reviewing's Confirm before posting to GitHub, which asks
  // before a comment. Accepting the report and publishing always ask.
  confirmPosts: boolean
  // onRelease opens the app's own release sheet of the public repository, while its fix waits
  // on a release and the app can make one; without it, the step says to make it elsewhere.
  onRelease?: ((offer: AfterMerge) => void) | undefined
}

export function AdvisoryPanel({ fork, ghsa, url, standing = '', confirmPosts, onRelease }: AdvisoryPanelProps) {
  const titleId = useId()
  const { advisory, checking, error, reload, set, leaving } = useAdvisory(fork, standing)
  const act = useMutation(actOnAdvisory)
  const [asking, setAsking] = useState<'' | 'accept' | 'comment' | 'publish'>('')
  // setting reports the versions being edited (VersionsForm).
  const [setting, setSetting] = useState(false)
  // writing is the comment being written, or null while none is.
  const [writing, setWriting] = useState<string | null>(null)
  const [said, setSaid] = useState('')
  // over is an advisory done with, whose private fork's clone, if the user has one, can go.
  const over = advisoryOver(advisory?.state ?? '')
  const clones = useQuery(() => foundForkClones(), [over], {
    enabled: over,
    log: 'could not look for the clone of the private fork',
  })
  const cloned = over && clones.data?.some((c) => c.fork === fork) === true
  const [removing, setRemoving] = useState(false)

  // release is the app's own way to release the fix, while that is what is next.
  const repo = advisory?.repo ?? ''
  const release = useQuery(() => offerReleaseOf(repo), [repo], {
    enabled: onRelease !== undefined && repo !== '' && advisory?.next === 'release',
    log: 'could not ask whether the app can release the fix',
  })
  const releases = advisory?.next === 'release' && release.data?.offer === true ? release.data : null

  const offered = (action: PanelAction) => advisory?.offers.find((o) => o.action === action)?.enabled === true

  const openPage = () => {
    leaving()
    openExternal(url)
  }

  // run does action on GitHub. Accepting and publishing keep their dialogs open, saying so,
  // until GitHub answers; a comment's button, and the versions' form, say so themselves.
  const run = async (action: PanelAction, packages: AdvisoryPackage[] = []) => {
    if (action === 'comment') {
      setAsking('')
    }

    setSaid('')

    const result = await act.run({
      fork,
      action,
      body: action === 'comment' ? (writing ?? '') : '',
      packages,
      // The publish dialog's button waits for its tick.
      understood: action === 'publish',
      updatedAt: advisory?.updatedAt ?? '',
    })

    setAsking('')

    if (result.ok) {
      set(result.data.advisory)
      setSaid(result.data.message)

      if (action === 'comment') {
        setWriting(null)
      }

      if (action === 'versions') {
        setSetting(false)
      }
    }
  }

  const state = advisoryState(advisory?.state ?? '')
  const known = advisory?.known === true
  // merging are the pull requests a merge on GitHub takes, whose commits its page leaves out.
  const merging = advisory?.next === 'merge_on_github' ? advisory.pulls.filter((p) => p.open && p.url !== '') : []

  return (
    <section aria-labelledby={titleId} className="space-y-3 rounded-md border border-info/45 bg-info/5 p-3 text-xs">
      <div className="flex items-center gap-2">
        <h3 id={titleId} className={`${captionClass} mr-auto`}>
          Security advisory
        </h3>
        <button
          type="button"
          disabled={checking}
          onClick={reload}
          aria-label="Read the advisory from GitHub again"
          title="Read the advisory from GitHub again"
          className={quietButtonClass}
        >
          <RefreshIcon className={`size-3 ${checking ? 'motion-safe:animate-spin' : ''}`} />
        </button>
      </div>
      {known && (
        <>
          <div className="flex flex-wrap gap-1.5">
            {advisory.severity !== '' && advisory.severity in severityLabels && (
              <ToneChip tone={severityTones[advisory.severity as keyof typeof severityTones]}>
                {severityLabels[advisory.severity as keyof typeof severityLabels]}
              </ToneChip>
            )}
            <ToneChip tone={state.tone}>{state.words}</ToneChip>
          </div>
          <p className="text-sm font-medium text-text">{advisory.summary}</p>
          <Affected advisory={advisory} />
          <FullText advisory={advisory} over={over} />
          <ol aria-label="Steps" className="space-y-1.5">
            {advisory.steps.map((s) => (
              <StepRow key={s.id} step={s} />
            ))}
          </ol>
        </>
      )}
      {advisory !== null && advisory.problem !== '' && <p className="text-warning">{advisory.problem}</p>}
      {error !== '' && <ErrorText error={error} />}
      {act.error !== '' && <ErrorText error={act.error} />}
      {said !== '' && (
        <p role="status" className="text-success">
          {said}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {offered('accept') && (
          <button
            type="button"
            disabled={act.pending}
            onClick={() => {
              setAsking('accept')
            }}
            className={advisory?.next === 'accept' ? primaryButtonClass : buttonClass}
          >
            Accept as draft…
          </button>
        )}
        {onRelease !== undefined && releases !== null && (
          <button
            type="button"
            title="Tag it and push the tag, from the release sheet, which shows what is in it first"
            onClick={() => {
              onRelease(releases)
            }}
            className={primaryButtonClass}
          >
            Release {repo.split('/').at(-1)}…
          </button>
        )}
        {offered('versions') && !setting && (advisory?.next === 'versions' || advisory?.next === 'publish') && (
          <button
            type="button"
            disabled={act.pending}
            onClick={() => {
              setSaid('')
              setSetting(true)
            }}
            className={advisory.next === 'versions' ? primaryButtonClass : quietButtonClass}
          >
            Set versions…
          </button>
        )}
        {offered('publish') && !setting && (
          <button
            type="button"
            disabled={act.pending}
            onClick={() => {
              setAsking('publish')
            }}
            className={primaryButtonClass}
          >
            Publish…
          </button>
        )}
        <button
          type="button"
          onClick={openPage}
          title={url}
          className={advisory?.next === 'merge_on_github' ? primaryButtonClass : quietButtonClass}
        >
          <ExternalIcon className="size-3" />
          {advisory?.next === 'merge_on_github' ? 'Merge on GitHub' : `Open ${ghsa} on GitHub`}
        </button>
        {merging.map((pull) => (
          <button
            key={pull.number}
            type="button"
            title="What merges: the advisory’s page lists the pull request, not its commits"
            onClick={() => {
              openExternal(`${pull.url}/commits`)
            }}
            className={quietButtonClass}
          >
            <ExternalIcon className="size-3" />
            Commits of #{pull.number}
          </button>
        ))}
        {cloned && (
          <button
            type="button"
            onClick={() => {
              setRemoving(true)
            }}
            className={buttonClass}
          >
            Remove its clone…
          </button>
        )}
        {offered('comment') && writing === null && (
          <button
            type="button"
            onClick={() => {
              setSaid('')
              setWriting('')
            }}
            className={quietButtonClass}
          >
            Comment…
          </button>
        )}
      </div>
      {setting && advisory !== null && (
        <VersionsForm
          // A read that changed the advisory starts the form over from what it says now.
          key={advisory.updatedAt}
          advisory={advisory}
          busy={act.pending}
          onSet={(packages) => {
            void run('versions', packages)
          }}
          onCancel={() => {
            setSetting(false)
          }}
        />
      )}
      {writing !== null && (
        <div className="space-y-2">
          <textarea
            aria-label="Comment on the advisory"
            placeholder="Only the people the advisory names see this"
            rows={3}
            value={writing}
            disabled={act.pending}
            onChange={(e) => {
              setWriting(e.target.value)
            }}
            className={`${fieldClass} w-full`}
          />
          <div className="flex gap-2">
            <button
              type="button"
              disabled={act.pending || writing.trim() === ''}
              onClick={() => {
                if (confirmPosts) {
                  setAsking('comment')
                } else {
                  void run('comment')
                }
              }}
              className={buttonClass}
            >
              {act.pending ? 'Commenting…' : 'Comment'}
            </button>
            <button
              type="button"
              disabled={act.pending}
              onClick={() => {
                setWriting(null)
              }}
              className={quietButtonClass}
            >
              Cancel
            </button>
          </div>
        </div>
      )}
      {known && <Comments advisory={advisory} />}
      {removing && (
        <ForkClonesDialog
          fork={fork}
          onClose={(removed) => {
            setRemoving(false)

            if (removed) {
              void clones.refetch()
            }
          }}
        />
      )}
      {asking === 'accept' && (
        <ConfirmDialog
          title={`Accept ${ghsa}?`}
          confirmLabel={act.pending ? 'Accepting…' : 'Accept as draft'}
          tone="primary"
          busy={act.pending}
          onCancel={() => {
            setAsking('')
          }}
          onConfirm={() => {
            void run('accept')
          }}
        >
          <p>
            The report becomes a draft advisory of <span className="font-medium text-text">{advisory?.repo}</span>. It
            stays private, and whoever reported it can see that you accepted it.
          </p>
        </ConfirmDialog>
      )}
      {asking === 'publish' && advisory !== null && (
        <PublishDialog
          advisory={advisory}
          busy={act.pending}
          onPublish={() => {
            void run('publish')
          }}
          onCancel={() => {
            setAsking('')
          }}
        />
      )}
      {asking === 'comment' && (
        <PostConfirmDialog
          title={`Comment on ${ghsa}?`}
          confirmLabel="Comment"
          does="This posts to the advisory, where only the people it names see it."
          text={writing ?? ''}
          onCancel={() => {
            setAsking('')
          }}
          onConfirm={() => {
            void run('comment')
          }}
        />
      )}
    </section>
  )
}
