// Settings → Pane's calls, a platform module of their own. The platform's index is in the
// script the window runs before its first paint, and so is every binding it imports; this
// module is imported only by the settings page (components/settings/PaneSettings.tsx), so its
// bindings load with that page's chunk. The test fake for it is installed once for every test
// file (src/test/setup.ts), as test/platform.tsx's panePlatform.

import * as pane from '../../bindings/github.com/mrz1836/nilbox/internal/pane'

export type { PaneStatus } from './index'

// paneStatus reads Pane as it is now: its install, whether it runs or runs without answering,
// its own switches (Pane's defaults before its first start, or why its config can't be read),
// and the login shell it types into. turnOffPaneAnalytics and turnOffPaneAttribution turn one
// of its switches off, each refused while Pane may be running, while a launch starts it, or
// for a Pane that isn't installed (and the analytics' for one too old), and each returns the
// status after. Pane's status holds no list, so the bindings need no narrowing.
export const {
  Status: paneStatus,
  TurnOffAnalytics: turnOffPaneAnalytics,
  TurnOffAttribution: turnOffPaneAttribution,
} = pane.Service
