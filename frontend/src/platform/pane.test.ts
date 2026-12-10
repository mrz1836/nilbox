import { describe, expect, it, vi } from 'vitest'

// The generated Pane service, which the module hands out as it is.
const service = vi.hoisted(() => ({ Status: vi.fn(), TurnOffAnalytics: vi.fn(), TurnOffAttribution: vi.fn() }))

vi.mock('../../bindings/github.com/mrz1836/nilbox/internal/pane', () => ({ Service: service }))

describe('the Pane platform module', () => {
  it('hands out Settings → Pane’s bound calls, each its own', async () => {
    // Every test file gets the fake (src/test/setup.ts); this reads the module itself.
    const pane = await vi.importActual<typeof import('./pane')>('./pane')

    expect(pane.paneStatus).toBe(service.Status)
    expect(pane.turnOffPaneAnalytics).toBe(service.TurnOffAnalytics)
    expect(pane.turnOffPaneAttribution).toBe(service.TurnOffAttribution)
  })
})
