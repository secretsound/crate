import { describe, expect, it } from 'vitest'
import { gestureAxis, reviewDonePatch, reviewSwipe, stepIndex, swipeOffset, SWIPE_LIMIT, SWIPE_THRESHOLD } from './review-queue'

describe('reviewSwipe', () => {
  it('needs a deliberate drag before it acts', () => {
    expect(reviewSwipe(0)).toBe('none')
    expect(reviewSwipe(SWIPE_THRESHOLD - 1)).toBe('none')
    expect(reviewSwipe(-(SWIPE_THRESHOLD - 1))).toBe('none')
    expect(reviewSwipe(SWIPE_THRESHOLD)).toBe('done')
    expect(reviewSwipe(SWIPE_THRESHOLD + 40)).toBe('done')
    expect(reviewSwipe(-SWIPE_THRESHOLD)).toBe('trash')
    expect(reviewSwipe(-SWIPE_THRESHOLD - 10)).toBe('trash')
    expect(reviewSwipe(Number.NaN)).toBe('none')
  })
})

describe('swipeOffset', () => {
  it('follows the finger and then stops', () => {
    expect(swipeOffset(40)).toBe(40)
    expect(swipeOffset(-20)).toBe(-20)
    expect(swipeOffset(SWIPE_LIMIT + 80)).toBe(SWIPE_LIMIT)
    expect(swipeOffset(-SWIPE_LIMIT - 80)).toBe(-SWIPE_LIMIT)
    expect(swipeOffset(Number.NaN)).toBe(0)
  })
})

describe('gestureAxis', () => {
  it('ignores a small jitter, swipes sideways, and scrolls up and down', () => {
    expect(gestureAxis(3, 2)).toBe('undecided')
    expect(gestureAxis(20, 4)).toBe('x')
    expect(gestureAxis(-30, 6)).toBe('x')
    expect(gestureAxis(4, 22)).toBe('y')
    expect(gestureAxis(12, 12)).toBe('y')
  })
})

describe('reviewDonePatch', () => {
  it('only clears needs review', () => {
    expect(reviewDonePatch()).toEqual({ needsReview: false })
    expect(Object.keys(reviewDonePatch())).toEqual(['needsReview'])
  })
})

describe('stepIndex', () => {
  it('moves within the queue', () => {
    expect(stepIndex(0, 3, 1)).toBe(1)
    expect(stepIndex(2, 3, 1)).toBe(2)
    expect(stepIndex(0, 3, -1)).toBe(0)
    expect(stepIndex(1, 0, 1)).toBe(0)
  })
})
