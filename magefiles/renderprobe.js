// measure:render's probe (magefiles/render.go). The target runs it in the window's page of a
// running build from source, through the inspector's js command, one step a call: it is an
// async function of the step's parameters, called as (probe)({"step":"security.filter"}),
// and it answers with numbers alone, { metrics: { filter_ms: 132.5, … } }, since the
// inspector clips what an evaluation gives back, or with why it stopped, { failed: "…" }.
// The steps' names and the metrics' are render.go's, which prints them: keep the two in
// step.
//
// WebKit times no long tasks, so an action is timed from just before it (performance.now())
// to the frame that has painted what it does: the probe looks at the page once React has
// flushed the action's own update, then at each animation frame, before that frame paints,
// and the frame after the one that first shows the result is the one that has painted it.
// While an interaction lasts (a scroll, Check now, Refresh), the probe keeps each frame's
// gap from the one before, whose median, 95th percentile, and longest, and how many are
// long frames (over 50 ms, a stall the eye notices), say how smoothly the window kept up.
//
// Every step starts from the top of the page area (App's <main>, which every view shares
// and scrolls) once the page has gone quiet, and puts back what it changed: the list shown,
// the order, the filter, a card unfolded. It clicks with the element's own click(), never
// nb.click, which scrolls first, and types as nb.type does: the field's value set through
// its native setter, then an input event, which React hears as typing.
async (params) => {
  'use strict'

  // longFrameMs is the gap past which a frame counts as long.
  const longFrameMs = 50

  // waitMs is how long the page may take to show what an action does, and slowMs how long a
  // scroll to the end of the page, a sweep, or a refresh may take.
  const waitMs = 60_000
  const slowMs = 120_000

  // quietMs is how long the page must go without a long frame before a step starts, and
  // settleMs how long a step waits for that at most.
  const quietMs = 500
  const settleMs = 15_000

  // noFrameMs is how long a page that says it shows may go without drawing a frame before
  // the probe takes its window to be covered: far longer than any one task of the app's.
  const noFrameMs = 30_000

  // endMs is how long a scroll stays at the end of the page before taking it for the end,
  // so a list that renders more as it is reached goes on.
  const endMs = 250

  // scrollStep is how far each frame scrolls the page area, in CSS pixels: 9,000 a second
  // at 60 frames, a brisk fling.
  const scrollStep = 150

  // queries are what each view's filter is typed with: a key its filter knows, which
  // narrows a list of any size to a part of it.
  const queries = { security: 'severity:critical', inbox: 'is:issue' }

  const hiddenWords =
    'the window stopped drawing frames: keep it in front and uncovered while magex measure:render runs, ' +
    'since a hidden window draws no frames to time'

  // Stop ends a step that can't go on, with a sentence that says why.
  class Stop extends Error {}

  const fail = (sentence) => {
    throw new Stop(sentence)
  }

  const now = () => performance.now()
  const tenth = (n) => Math.round(n * 10) / 10

  // nextFrame resolves at the next animation frame, with its time, or stops the step when
  // none comes, as from a window hidden or covered: at once once the page says it is
  // hidden, or after noFrameMs without a frame. A frame that is only late, behind a long
  // task, is waited for.
  const nextFrame = () =>
    new Promise((resolve, reject) => {
      const start = now()
      let timer = 0

      const check = () => {
        if (document.visibilityState === 'hidden' || now() - start >= noFrameMs) {
          reject(new Stop(hiddenWords))
        } else {
          timer = setTimeout(check, 1000)
        }
      }

      timer = setTimeout(check, 1000)

      requestAnimationFrame((time) => {
        clearTimeout(timer)
        resolve(time)
      })
    })

  // waitUntil waits, frame by frame, until done() holds, and reports whether it did within
  // ms.
  const waitUntil = async (done, ms) => {
    const start = now()

    while (!done()) {
      if (now() - start > ms) {
        return false
      }

      await nextFrame()
    }

    return true
  }

  // paint waits until done() says the page shows what an action did, and returns the time
  // the frame after the one that painted it starts; after ms it stops the step, saying
  // what did not happen in how long.
  const paint = async (done, ms, what) => {
    const start = now()

    // React flushes a click's own update in a microtask the click queued before this one.
    await Promise.resolve()

    if (done()) {
      await nextFrame()
    } else {
      for (;;) {
        await nextFrame()

        if (done()) {
          break
        }

        if (now() - start > ms) {
          fail(`${what} within ${ms / 1000} s`)
        }
      }
    }

    await nextFrame()

    return now()
  }

  // timed does act and returns how long the page took to paint what done() waits for, in
  // milliseconds to a tenth.
  const timed = async (act, done, what, ms = waitMs) => {
    const start = now()

    act()

    return tenth((await paint(done, ms, what)) - start)
  }

  // settle waits for the page to go quiet, quietMs without a long frame, or settleMs at
  // most, so a step starts with nothing left over from the one before.
  const settle = async () => {
    const start = now()
    let last = await nextFrame()
    let quiet = now()

    while (now() - quiet < quietMs && now() - start < settleMs) {
      const time = await nextFrame()

      if (time - last > longFrameMs) {
        quiet = now()
      }

      last = time
    }
  }

  // sample keeps each frame's gap from the one before, until the function it returns is
  // called, which returns the gaps.
  const sample = () => {
    const gaps = []
    let last = null
    let on = true

    const tick = (time) => {
      if (!on) {
        return
      }

      if (last !== null) {
        gaps.push(time - last)
      }

      last = time
      requestAnimationFrame(tick)
    }

    requestAnimationFrame(tick)

    return () => {
      on = false

      return gaps
    }
  }

  // spread is the median, the 95th percentile (by nearest rank), and the longest of gaps,
  // each to a tenth, and how many are long frames.
  const spread = (gaps) => {
    const sorted = [...gaps].sort((a, b) => a - b)
    const rank = (p) => (sorted.length === 0 ? 0 : sorted[Math.max(0, Math.ceil((p / 100) * sorted.length) - 1)])

    return {
      p50: tenth(rank(50)),
      p95: tenth(rank(95)),
      max: tenth(sorted.at(-1) ?? 0),
      long: gaps.filter((gap) => gap > longFrameMs).length,
    }
  }

  const $ = (selector, root = document) => root?.querySelector(selector) ?? null
  const count = (selector, root) => (root ? root.querySelectorAll(selector).length : 0)
  const shown = (el) => el !== null && el !== undefined && el.isConnected && el.getClientRects().length > 0

  // nodes counts the page's elements, every view kept mounted included.
  const nodes = () => document.getElementsByTagName('*').length

  // area is the page area, App's <main>, which every view shares and scrolls, and toTop
  // scrolls it back to its top.
  const area = () => $('main') ?? fail('the window has no page area (main) to measure')

  const toTop = () => {
    area().scrollTop = 0
  }

  // viewTab is the toolbar's tab of the view label names, and pressed whether it shows.
  const viewTab = (label) => $(`nav[aria-label="Views"] button[aria-label="${label}"]`)
  const pressed = (label) => viewTab(label)?.getAttribute('aria-pressed') === 'true'

  // press clicks el as the user's click reaches the app, without scrolling it into view
  // first as nb.click does; what names it, should it be missing.
  const press = (el, what) => {
    if (el === null || el === undefined) {
      fail(`${what} is not in the window`)
    }

    el.click()
  }

  // alerts is the Security tab's list, cards counts its cards, and securityShown says the
  // tab shows it.
  const alerts = () => $('section[aria-label="Security alerts"]')
  const cards = () => count('li[data-card]', alerts())
  const securityShown = () => pressed('Security') && shown(alerts())

  // inbox is the inbox's page: the first in the page area, which keeps every view it has
  // shown and hides all but one. rows counts its cards, and inboxShown says it shows.
  const inbox = () => area().firstElementChild
  const rows = () => count('li[data-item-id]', inbox())
  const inboxShown = () => pressed('Inbox') && shown(inbox())

  // show opens the view the toolbar's tab label names, unless it shows already, and waits
  // until isShown says it does.
  const show = async (label, isShown) => {
    if (isShown()) {
      return
    }

    press(viewTab(label), `The ${label} tab`)

    if (!(await waitUntil(isShown, waitMs))) {
      fail(`the ${label} tab did not show within ${waitMs / 1000} s`)
    }
  }

  // begin shows a view, as show does, at the top of the page area, once the page is quiet.
  const begin = async (label, isShown) => {
    await show(label, isShown)
    toTop()
    await settle()
  }

  // listTab is a list's tab in section by its value (open, snoozed, inbox…), and chosen
  // whether it is the tab the list shows.
  const listTab = (section, value) => $(`[role="tab"][id$="-tab-${value}"]`, section)
  const chosen = (section, value) => listTab(section, value)?.getAttribute('aria-selected') === 'true'

  // turn times the list in section turning from its tab home to away, then back, and puts
  // it back on home whatever happens.
  const turn = async (section, home, away) => {
    try {
      const there = await timed(
        () => press(listTab(section, away), `The ${away} tab`),
        () => chosen(section, away),
        `the list did not turn to its ${away} tab`,
      )

      toTop()
      await settle()

      const back = await timed(
        () => press(listTab(section, home), `The ${home} tab`),
        () => chosen(section, home),
        `the list did not turn back to its ${home} tab`,
      )

      return { there, back }
    } finally {
      if (!chosen(section, home)) {
        listTab(section, home)?.click()
        await waitUntil(() => chosen(section, home), waitMs)
      }
    }
  }

  // saidOf is where the toolbar's filter field says how much it matches, for a screen
  // reader: empty while it filters nothing.
  const saidOf = (field) => {
    for (let el = field.parentElement; el !== null; el = el.parentElement) {
      const status = $('[role="status"]', el)

      if (status !== null) {
        return status
      }
    }

    return fail('the filter field says nothing of what it matches')
  }

  // filter types query into the toolbar's filter field named name at once, as a paste
  // does, and times the paint of the list it narrows to, counting what is left with
  // countOf; then it clears the field and times the paint of the whole list again.
  const filter = async (name, query, countOf) => {
    const field = $(`header input[role="combobox"][aria-label="${name}"]`) ?? fail(`the toolbar has no “${name}” field`)
    const said = saidOf(field)
    const all = countOf()

    // type sets the field's value through its native setter, as typing does, which React
    // then hears from the input event.
    const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
    const type = (text) => {
      setValue.call(field, text)
      field.dispatchEvent(new Event('input', { bubbles: true }))
    }

    field.focus({ preventScroll: true })
    await settle()

    try {
      // The list follows the query a step behind (useDeferredValue), and the field's count
      // comes with it.
      const narrowed = await timed(
        () => type(query),
        () => said.textContent.trim() !== '',
        `the list did not narrow to “${query}”`,
      )
      const left = countOf()

      await settle()

      const cleared = await timed(
        () => type(''),
        () => said.textContent.trim() === '' && countOf() === all,
        'the list did not show whole again once the filter was cleared',
      )

      return { narrowed, left, cleared }
    } finally {
      if (field.value !== '') {
        type('')
        await waitUntil(() => countOf() === all, waitMs)
      }

      field.blur()
    }
  }

  // scroll scrolls the page area from its top to its end, scrollStep a frame, as a fling
  // does, going on while the page grows under it, and returns how long it took to reach
  // the end, how many frames drew a step on the way, and their gaps' spread.
  const scroll = async () => {
    const page = area()
    const gaps = []
    let last = await nextFrame()
    const start = now()
    let reached = start
    let atEnd = null

    for (;;) {
      const end = page.scrollHeight - page.clientHeight
      const stepped = page.scrollTop < end - 1

      if (stepped) {
        page.scrollTop = Math.min(end, page.scrollTop + scrollStep)
        atEnd = null
      } else {
        if (atEnd === null) {
          atEnd = now()
          reached = atEnd
        }

        if (now() - atEnd >= endMs) {
          break
        }
      }

      if (now() - start > slowMs) {
        fail(`the scroll did not reach the end of the page within ${slowMs / 1000} s`)
      }

      const time = await nextFrame()

      if (stepped) {
        gaps.push(time - last)
      }

      last = time
    }

    return { ms: tenth(reached - start), frames: gaps.length, ...spread(gaps) }
  }

  // during does act, which starts work the page shows as busy() until it ends, and returns
  // how long the page took to paint its end, with the spread of the gaps of the frames
  // drawn from act until the page is quiet again, what the work's result redraws included.
  // Work that ends before the page ever shows it busy ends once it is not, after 2 s.
  const during = async (act, busy, what) => {
    const gaps = sample()
    const start = now()
    let seen = false

    act()

    const end = await paint(
      () => {
        seen ||= busy()

        return (seen || now() - start > 2000) && !busy()
      },
      slowMs,
      what,
    )

    await settle()

    return { ms: tenth(end - start), ...spread(gaps()) }
  }

  // barButton is the button of the bar atop page (RefreshBar: Refresh, Check now), if it
  // says one of words.
  const barButton = (page, words) => {
    const button = $('button', page?.firstElementChild)

    return button !== null && words.includes(button.textContent.trim()) ? button : null
  }

  // work times a click on the bar's button atop page, which says idle while nothing reads,
  // and other words while it does, until what it started has ended and painted; a read
  // already under way is waited out first.
  const work = async (page, idle, words, what) => {
    const button = () => barButton(page, [idle, ...words])
    const busy = () => button() === null || button().disabled || button().textContent.trim() !== idle

    if (button() === null) {
      fail(`the page has no ${idle} button`)
    }

    if (!(await waitUntil(() => !busy(), slowMs))) {
      fail(`a read already under way did not end within ${slowMs / 1000} s`)
    }

    await settle()

    return during(() => press(button(), idle), busy, what)
  }

  // lensOf is the Security tab's lens of value (repo, fix), and lens the value shown.
  const lensOf = (value) => $(`[role="radiogroup"][aria-label="Show alerts by"] input[value="${value}"]`, alerts())
  const lens = () =>
    $('[role="radiogroup"][aria-label="Show alerts by"] input:checked', alerts())?.value ??
    fail('the Security tab shows no lens to change')

  // drawnIn reports the alerts drawn as cards of the lens value alone, some of them: a
  // repository's card is keyed repo:…, a card by fix any other way.
  const drawnIn = (value) => {
    const drawn = Array.from(alerts()?.querySelectorAll('li[data-card]') ?? [])

    return drawn.length > 0 && drawn.every((c) => c.getAttribute('data-card').startsWith('repo:') === (value === 'repo'))
  }

  // inLens shows the alerts in the lens value, unless they show in it already, until its
  // cards have painted, at the top of the page area.
  const inLens = async (value) => {
    if (lens() === value) {
      return
    }

    press(lensOf(value), `The ${value} lens`)

    if (!(await waitUntil(() => lensOf(value)?.checked === true && drawnIn(value), waitMs))) {
      fail(`the alerts did not show in the ${value} lens`)
    }

    toTop()
    await settle()
  }

  // biggestRepo is the Security tab's repository card with the most fixes, the first of
  // those.
  const biggestRepo = () => {
    let most = null
    let n = 0

    for (const card of alerts()?.querySelectorAll('li[data-card^="repo:"]') ?? []) {
      const fixes = Number(card.getAttribute('data-fixes'))

      if (fixes > n) {
        most = card
        n = fixes
      }
    }

    return most ?? fail('the Security tab shows no repository to unfold')
  }

  // biggestCard is the Security tab's card with the most rows, the first of those.
  const biggestCard = () => {
    let most = null
    let n = 0

    for (const card of alerts()?.querySelectorAll('li[data-card]') ?? []) {
      const rowsIn = card.querySelectorAll('li[data-row]').length

      if (rowsIn > n) {
        most = card
        n = rowsIn
      }
    }

    return most ?? fail('the Security tab shows no card to unfold')
  }

  // biggestList is the inbox's list holding the most cards whose tabs show it open on its
  // own, or null: the Pinned group has no tab to turn to.
  const biggestList = () => {
    let most = null
    let n = 0

    for (const section of inbox()?.querySelectorAll('section[aria-label]') ?? []) {
      const panel = $('[role="tabpanel"]', section)
      const cardsIn = count('li[data-item-id]', section)
      const turnable = listTab(section, 'snoozed') !== null && chosen(section, 'inbox')

      if (shown(section) && panel !== null && !panel.hidden && turnable && cardsIn > n) {
        most = section
        n = cardsIn
      }
    }

    return most
  }

  const noAlerts =
    'the Security tab shows no alerts to time: measure a sandbox with sample alerts ' +
    '(magex app:fresh inbox=300 alerts=500, then data= its folder)'

  const steps = {
    // mark marks the page, so ready tells the page that loads after a reload from this one.
    'mark': () => {
      window.__measureRender = true

      return {}
    },

    // ready says whether the page has loaded again since mark, as far as the window's views,
    // or what it waits for.
    'ready': () => {
      if (window.__measureRender === true) {
        return { ready: false, waiting: 'the page has not begun loading again' }
      }

      if (document.readyState !== 'complete') {
        return { ready: false, waiting: 'the page is still loading' }
      }

      if (viewTab('Inbox') === null) {
        return { ready: false, waiting: 'the window has not drawn its views yet' }
      }

      return { ready: true }
    },

    // settle waits for a page that has loaded to go quiet: with the inbox's cards drawn
    // when params.inbox asks for them, and, when params.security does, the Security tab,
    // its alerts read (its tab counts them), which it says whether the window has.
    'settle': async () => {
      if (document.visibilityState === 'hidden') {
        fail(hiddenWords)
      }

      await settle()

      if (params.inbox && !(await waitUntil(() => rows() > 0, 30_000))) {
        fail(
          'the inbox shows no cards to time: measure a sandbox with a sample inbox ' +
            '(magex app:fresh inbox=300 alerts=500, then data= its folder)',
        )
      }

      const security = params.security === true && (await waitUntil(() => viewTab('Security') !== null, 15_000))

      if (security) {
        await waitUntil(() => $('[data-testid="security-count"]') !== null, 10_000)
      }

      await settle()

      return { security }
    },

    // security.first times the Security tab's first open since the page loaded, its lazy
    // code included, from the inbox.
    'security.first': async () => {
      await begin('Inbox', inboxShown)

      const ms = await timed(
        () => press(viewTab('Security'), 'The Security tab'),
        securityShown,
        'the Security tab did not show its alerts',
      )

      if (cards() === 0) {
        fail(noAlerts)
      }

      return { metrics: { open_first_ms: ms, cards_open: cards(), nodes_open: nodes() } }
    },

    // security.open times the Security tab's open again from the inbox, kept mounted.
    'security.open': async () => {
      await begin('Inbox', inboxShown)

      const ms = await timed(
        () => press(viewTab('Security'), 'The Security tab'),
        () => securityShown() && cards() > 0,
        'the Security tab did not show its alerts again',
      )

      return { metrics: { open_ms: ms } }
    },

    // security.tabs times the alerts turning from Open to Snoozed, and back.
    'security.tabs': async () => {
      await begin('Security', securityShown)

      const times = await turn(alerts(), 'open', 'snoozed')

      return { metrics: { tab_ms: times.there, tab_back_ms: times.back } }
    },

    // security.sort times the alerts' order changing to Recent (to Level from Recent), and
    // back, which Go orders and keeps.
    'security.sort': async () => {
      await begin('Security', securityShown)

      const order = (value) => $(`[role="radiogroup"][aria-label="Sort alerts by"] input[value="${value}"]`, alerts())
      const was =
        $('[role="radiogroup"][aria-label="Sort alerts by"] input:checked', alerts())?.value ??
        fail('the Security tab shows no order to change')
      const other = was === 'recent' ? 'level' : 'recent'

      try {
        const to = await timed(
          () => press(order(other), `The ${other} order`),
          () => order(other)?.checked === true,
          `the alerts did not show in the ${other} order`,
        )

        toTop()
        await settle()

        const back = await timed(
          () => press(order(was), `The ${was} order`),
          () => order(was)?.checked === true,
          `the alerts did not show in the ${was} order again`,
        )

        return { metrics: { sort_ms: to, sort_back_ms: back } }
      } finally {
        if (order(was)?.checked === false) {
          order(was).click()
          await waitUntil(() => order(was)?.checked === true, waitMs)
        }
      }
    },

    // security.filter times the toolbar's filter narrowing the alerts, and clearing.
    'security.filter': async () => {
      await begin('Security', securityShown)

      const typed = await filter('Filter alerts', queries.security, cards)

      return { metrics: { filter_ms: typed.narrowed, filter_cards: typed.left, filter_clear_ms: typed.cleared } }
    },

    // security.scroll times a scroll through the alerts to the end, and counts what is
    // mounted there.
    'security.scroll': async () => {
      await begin('Security', securityShown)

      try {
        const s = await scroll()

        return {
          metrics: {
            scroll_ms: s.ms,
            scroll_frames: s.frames,
            scroll_p50_ms: s.p50,
            scroll_p95_ms: s.p95,
            scroll_max_ms: s.max,
            scroll_long_frames: s.long,
            cards_end: cards(),
            nodes_end: nodes(),
          },
        }
      } finally {
        toTop()
      }
    },

    // security.unfold_repo times the repository with the most fixes unfolding them (its
    // name's click), each group's first fixes, where it is in the list as the scroll left it,
    // then Show all, every one; then folds it again. It shows the repository lens first.
    'security.unfold_repo': async () => {
      await begin('Security', securityShown)

      const was = lens()
      let card = null
      const unfolded = () => card !== null && $('[data-units]', card) !== null

      try {
        await inLens('repo')

        card = biggestRepo()

        const title = $('button[data-card-title]', card) ?? fail('the biggest repository has no name to unfold it by')

        card.scrollIntoView({ block: 'start' })
        await settle()

        const ms = await timed(
          () => press(title, 'The repository’s name'),
          unfolded,
          'the repository did not unfold its fixes',
        )
        const metrics = { unfold_repo_ms: ms, unfold_repo_fixes: count('li[data-unit]', card) }
        const all = $('button[data-show-all]', card)

        // A repository whose every fix shows at once has no Show all to time.
        if (all === null) {
          return { metrics }
        }

        await settle()

        const allMs = await timed(
          () => press(all, 'Show all'),
          () => $('button[data-show-all]', card) === null,
          'the repository did not show all its fixes',
        )

        return { metrics: { ...metrics, unfold_all_ms: allMs, unfold_all_fixes: count('li[data-unit]', card) } }
      } finally {
        if (unfolded()) {
          $('button[data-card-title]', card)?.click()
          await waitUntil(() => !unfolded(), waitMs)
        }

        // The lens the step found, which it showed the repositories in place of.
        await inLens(was)
        toTop()
      }
    },

    // security.lens times the alerts turning to the other lens (fixes from repositories, or
    // back), to the paint of its first cards, counting the cards then drawn, and back.
    'security.lens': async () => {
      await begin('Security', securityShown)

      const was = lens()
      const other = was === 'repo' ? 'fix' : 'repo'

      try {
        const to = await timed(
          () => press(lensOf(other), `The ${other} lens`),
          () => lensOf(other)?.checked === true && drawnIn(other),
          `the alerts did not show in the ${other} lens`,
        )
        const drawn = cards()

        toTop()
        await settle()

        const back = await timed(
          () => press(lensOf(was), `The ${was} lens`),
          () => lensOf(was)?.checked === true && drawnIn(was),
          `the alerts did not show in the ${was} lens again`,
        )

        return { metrics: { lens_ms: to, lens_cards: drawn, lens_back_ms: back } }
      } finally {
        await inLens(was)
      }
    },

    // security.select times select mode in the repository lens, at the top of the page area:
    // Select turning it on, to the paint of the list marked (data-selecting), the first box
    // a repository may tick ticked, to the paint of the bulk bar, and Select turning it off
    // again, every tick gone. It puts back select mode and the lens it found.
    'security.select': async () => {
      await begin('Security', securityShown)

      const was = lens()
      const selectButton = () => $('button[data-select]', alerts())
      const selecting = () => alerts()?.hasAttribute('data-selecting') === true
      const bar = () => $('[data-bulk-bar]', alerts())

      try {
        await inLens('repo')

        const ms = await timed(() => press(selectButton(), 'Select'), selecting, 'select mode did not turn on')

        await settle()

        const box =
          $('li[data-card^="repo:"] input[data-select-card]:not(:disabled)', alerts()) ??
          fail('the Security tab shows no repository with a fix to tick')
        const tickMs = await timed(
          () => press(box, 'A repository’s box'),
          () => bar() !== null,
          'the bulk bar did not show',
        )

        await settle()

        const offMs = await timed(
          () => press(selectButton(), 'Select'),
          () => !selecting() && bar() === null,
          'select mode did not turn off',
        )

        return { metrics: { select_ms: ms, select_tick_ms: tickMs, select_off_ms: offMs } }
      } finally {
        if (selecting()) {
          selectButton()?.click()
          await waitUntil(() => !selecting(), waitMs)
        }

        await inLens(was)
        toTop()
      }
    },

    // security.unfold times the card by fix with the most rows unfolding them all (its
    // title's click), at the top of the page area, then folds it again. It shows the fix
    // lens first, its first page drawn, and the lens it found after.
    'security.unfold': async () => {
      await begin('Security', securityShown)

      const was = lens()

      await inLens('fix')

      const card = biggestCard()
      const title = $('button[data-card-title]', card) ?? fail('the biggest card has no title to unfold it by')
      const folded = () => $('li[data-row]:not([data-open])', card) !== null

      card.scrollIntoView({ block: 'start' })
      await settle()

      try {
        const ms = await timed(() => press(title, 'The card’s title'), () => !folded(), 'the card did not unfold its rows')

        return { metrics: { unfold_ms: ms, unfold_rows: count('li[data-row]', card) } }
      } finally {
        if ($('li[data-row][data-open]', card) !== null && !folded()) {
          title.click()
          await waitUntil(() => $('li[data-row][data-open]', card) === null, waitMs)
        }

        await inLens(was)
        toTop()
      }
    },

    // security.check times Check now, from its click to the painted end of the sweep.
    'security.check': async () => {
      await begin('Security', securityShown)

      const s = await work(alerts().parentElement, 'Check now', ['Checking…'], 'the sweep Check now started did not end')

      return { metrics: { check_ms: s.ms, check_p95_ms: s.p95, check_max_ms: s.max, check_long_frames: s.long } }
    },

    // inbox.open times the inbox's open from the Security tab, or from Prompts without one:
    // the view it leaves only has to show in the inbox's place.
    'inbox.open': async () => {
      const from = viewTab('Security') !== null ? 'Security' : 'Prompts'

      await begin(from, () => pressed(from) && !shown(inbox()))

      const ms = await timed(
        () => press(viewTab('Inbox'), 'The Inbox tab'),
        () => inboxShown() && rows() > 0,
        'the inbox did not show its cards',
      )

      return { metrics: { open_ms: ms, rows_open: rows(), nodes_open: nodes() } }
    },

    // inbox.tabs times the inbox's biggest list turning to its Snoozed tab, and back; an
    // inbox with no list to turn measures nothing.
    'inbox.tabs': async () => {
      await begin('Inbox', inboxShown)

      const list = biggestList()

      if (list === null) {
        return { metrics: {} }
      }

      const times = await turn(list, 'inbox', 'snoozed')

      return { metrics: { tab_ms: times.there, tab_back_ms: times.back } }
    },

    // inbox.filter times the toolbar's filter narrowing the inbox, and clearing.
    'inbox.filter': async () => {
      await begin('Inbox', inboxShown)

      const typed = await filter('Filter inbox', queries.inbox, rows)

      return { metrics: { filter_ms: typed.narrowed, filter_rows: typed.left, filter_clear_ms: typed.cleared } }
    },

    // inbox.scroll times a scroll through the inbox to the end, and counts what is mounted
    // there.
    'inbox.scroll': async () => {
      await begin('Inbox', inboxShown)

      try {
        const s = await scroll()

        return {
          metrics: {
            scroll_ms: s.ms,
            scroll_frames: s.frames,
            scroll_p50_ms: s.p50,
            scroll_p95_ms: s.p95,
            scroll_max_ms: s.max,
            scroll_long_frames: s.long,
            rows_end: rows(),
            nodes_end: nodes(),
          },
        }
      } finally {
        toTop()
      }
    },

    // inbox.refresh times Refresh, from its click to the painted end of the refresh.
    'inbox.refresh': async () => {
      await begin('Inbox', inboxShown)

      const s = await work(inbox(), 'Refresh', ['Refreshing…', 'Retrying…'], 'the refresh did not end')

      return {
        metrics: { refresh_ms: s.ms, refresh_p95_ms: s.p95, refresh_max_ms: s.max, refresh_long_frames: s.long },
      }
    },
  }

  const name = String(params?.step)

  if (!Object.hasOwn(steps, name)) {
    return { failed: `the probe has no step “${name}”` }
  }

  try {
    return await steps[name]()
  } catch (error) {
    return { failed: error instanceof Stop ? error.message : String(error) }
  }
}
