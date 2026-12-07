// The theme: the user's choice of palette, and switching the page to it.
//
// The generated theme.css gives every theme token both palettes' values, light-dark(), and
// the root's color-scheme picks one: the dark palette under prefers-color-scheme: dark, so
// the first paint follows the web view's appearance before any script runs. On macOS the
// desktop shell pins that appearance to a Light or Dark theme before the window opens, and
// leaves it to the system for System, so the first frame already shows the chosen palette.
// From then on the page pins the palette it shows on <html> (data-theme wins over the
// media query) and cross-fades on a switch.

import type { CSSProperties } from 'react'

import { palettes } from '../generated/brand'
import type { Theme } from '../platform'
import { prefersReducedMotion } from './motion'

export type { Theme }

// themes are the choices, in the order Settings offers them.
export const themes: readonly Theme[] = ['system', 'light', 'dark']

// defaultTheme is the theme of a fresh install, and the one shown until the stored theme
// has loaded.
export const defaultTheme: Theme = 'system'

// colorProperty is a palette token's custom property, as theme.css names it from the
// token's name in kebab case: --color-severity-high for severityHigh.
export function colorProperty(token: string): string {
  return `--color-${token.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}`
}

// darkTokens set an element in the dark palette in either theme, as a terminal is, such as
// the inbox-nil party's and the setup's Finish log. Every utility and style inside reads
// the theme's --color-* tokens, so overriding them here is enough. color-scheme alone would
// not do: the bundle's tokens resolve once, on the root, for the page's theme.
export const darkTokens: CSSProperties = {
  colorScheme: 'dark',
  ...Object.fromEntries(Object.entries(palettes.dark).map(([token, value]) => [colorProperty(token), value])),
}

// darkQuery matches while the web view's appearance is dark: the system's, or the one the
// desktop shell pinned for a Light or Dark theme.
export const darkQuery = '(prefers-color-scheme: dark)'

// resolveDark reports whether a theme shows the dark palette while the appearance is dark
// or light.
export function resolveDark(theme: Theme, appearanceDark: boolean): boolean {
  switch (theme) {
    case 'dark':
      return true
    case 'light':
      return false
    case 'system':
      return appearanceDark
  }
}

type Scheme = 'light' | 'dark'

// pin shows a palette. color-scheme picks each token's side of light-dark() and draws
// native controls and scrollbars to match. data-theme sets the same color-scheme from the
// stylesheet, which is what switches the tokens in the bundle: its CSS stands in for
// light-dark() on WebKit releases without it, and only a stylesheet rule can drive that.
function pin(root: HTMLElement, scheme: Scheme): void {
  root.dataset.theme = scheme
  root.style.colorScheme = scheme
}

// SchemeSwitch moves the page to the dark (true) or light (false) palette. With animate,
// the whole window cross-fades.
export type SchemeSwitch = (dark: boolean, animate: boolean) => void

// schemeSwitch returns the switch for a window's page. A switch to the palette already
// shown, or already on its way, does nothing. An animated switch runs as a view transition
// (styled in index.css); without view transitions, or when the system asks for less
// motion, it switches at once. Each switch shows the latest palette asked for, so a quick
// second switch can never be undone by the first one finishing late.
export function schemeSwitch(win: Window = window): SchemeSwitch {
  const doc = win.document
  const root = doc.documentElement
  // target is the palette shown, or on its way while a cross-fade is under way.
  let target = root.dataset.theme

  const show = () => {
    if (target === 'light' || target === 'dark') {
      pin(root, target)
    }
  }

  return (dark, animate) => {
    const scheme: Scheme = dark ? 'dark' : 'light'
    if (scheme === target) {
      return
    }

    target = scheme

    if (!animate || !('startViewTransition' in doc) || prefersReducedMotion(win)) {
      show()

      return
    }

    // A newer switch skips this one's cross-fade, which rejects ready; its update still
    // runs and shows the latest palette, so there is nothing to recover.
    doc.startViewTransition(show).ready.catch(() => undefined)
  }
}
