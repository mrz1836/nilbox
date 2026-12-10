import { describe, expect, it } from 'vitest'

import { installProgressText, megabytes } from './tools'

describe('megabytes', () => {
  it('counts in megabytes to one decimal, as Finder does', () => {
    expect(megabytes(0)).toBe('0.0')
    expect(megabytes(3_140_000)).toBe('3.1')
    expect(megabytes(9_400_000)).toBe('9.4')
  })
})

describe('installProgressText', () => {
  it('says how far an install has got, and names the tool whose own updater runs', () => {
    expect(installProgressText({ step: 'downloading', done: 3_140_000, total: 9_400_000 }, 'magex')).toBe(
      'Downloading… 3.1 of 9.4 MB',
    )
    expect(installProgressText({ step: 'downloading', done: 0, total: 0 }, 'magex')).toBe('Downloading…')
    expect(installProgressText({ step: 'verifying', done: 0, total: 0 }, 'magex')).toBe('Checking the checksum…')
    expect(installProgressText({ step: 'trying', done: 0, total: 0 }, 'magex')).toBe('Trying it…')
    expect(installProgressText({ step: 'updating', done: 0, total: 0 }, 'magex')).toBe('magex is updating itself…')
    expect(installProgressText({ step: 'installing', done: 0, total: 0 }, 'magex')).toBe('Installing…')
  })
})
