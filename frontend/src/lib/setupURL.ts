// Whether the page's URL says the first-run setup shows. The first paint reads it, so it is
// apart from the setup's own words (lib/setup), which load with the setup.

// setupParam is the query parameter of the page's URL that says the setup shows, as
// setupValue (internal/desktop's SetupParam and SetupValue). The page reads it before its
// first render, so its first frame is the setup's, never a flash of the inbox; the stored
// state, read next, is what counts.
const setupParam = 'setup'
const setupValue = '1'

// setupFromURL reports whether a page URL's query string says the setup shows.
export function setupFromURL(search: string): boolean {
  return new URLSearchParams(search).get(setupParam) === setupValue
}

// urlWithoutSetup returns the URL href without the setup parameter, or null when it has
// none: once the setup ends, a reload must not open it again.
export function urlWithoutSetup(href: string): string | null {
  const url = new URL(href)

  if (!url.searchParams.has(setupParam)) {
    return null
  }

  url.searchParams.delete(setupParam)

  return url.toString()
}
