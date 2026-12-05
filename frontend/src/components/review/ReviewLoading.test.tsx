import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import {
  DescriptionSkeleton,
  DiffLinesSkeleton,
  DiffSkeleton,
  FileListSkeleton,
  SummarySkeleton,
} from './ReviewLoading'

describe('the placeholders', () => {
  it('are all hidden from assistive technology', () => {
    const { container } = render(
      <>
        <FileListSkeleton />
        <DescriptionSkeleton />
        <DiffSkeleton />
        <SummarySkeleton />
      </>,
    )

    // Every placeholder sits inside something hidden from assistive technology.
    const placeholders = [...container.querySelectorAll('.skeleton')]
    expect(placeholders.length).toBeGreaterThan(10)
    expect(placeholders.every((p) => p.closest('[aria-hidden="true"]') !== null)).toBe(true)
  })
})

describe('DiffLinesSkeleton', () => {
  it('shows as many lines as asked, at most a hunk', () => {
    const { container, rerender } = render(<DiffLinesSkeleton lines={3} />)

    expect(container.querySelectorAll('[aria-hidden="true"] > div')).toHaveLength(3)

    rerender(<DiffLinesSkeleton lines={50} />)
    expect(container.querySelectorAll('[aria-hidden="true"] > div')).toHaveLength(8)
  })
})
