/** A rightward drag past this distance marks the document reviewed. Leftward trashes it. */
export const SWIPE_THRESHOLD = 96

/** Cap the card’s travel so a fast flick doesn’t throw it off the screen. */
export const SWIPE_LIMIT = 144

export type ReviewAction = 'done' | 'trash' | 'none'

/** Positive `deltaX` is a swipe to the right. */
export function reviewSwipe(deltaX: number, threshold = SWIPE_THRESHOLD): ReviewAction {
  if (!Number.isFinite(deltaX)) return 'none'
  if (deltaX >= threshold) return 'done'
  if (deltaX <= -threshold) return 'trash'
  return 'none'
}

export function swipeOffset(deltaX: number, limit = SWIPE_LIMIT): number {
  if (!Number.isFinite(deltaX)) return 0
  const cap = Math.abs(limit)
  return Math.max(-cap, Math.min(cap, deltaX))
}

export type GestureAxis = 'x' | 'y' | 'undecided'

/**
 * A mostly vertical drag is a scroll. A mostly horizontal drag is a review swipe.
 * Equal movement prefers scrolling so a shaky vertical flick doesn’t trash a document.
 */
export function gestureAxis(dx: number, dy: number, slop = 8): GestureAxis {
  if (!Number.isFinite(dx) || !Number.isFinite(dy)) return 'undecided'
  if (Math.abs(dx) < slop && Math.abs(dy) < slop) return 'undecided'
  return Math.abs(dx) > Math.abs(dy) ? 'x' : 'y'
}

/** Done only clears the review flag. Page edits are saved on their own. */
export function reviewDonePatch(): { needsReview: false } {
  return { needsReview: false }
}

export function stepIndex(index: number, length: number, delta: number): number {
  if (length <= 0) return 0
  const next = index + delta
  if (!Number.isFinite(next)) return Math.min(Math.max(index, 0), length - 1)
  return Math.min(length - 1, Math.max(0, next))
}
