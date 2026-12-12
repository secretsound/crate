/** One page in the inbox editor, still pointing at its source page. */
export interface EditPage {
  source: number
  rotate: number
  blank: boolean
}

/** Working copy of a document's pages. Splits follow the source page, so they survive reordering. */
export interface PagePlan {
  pages: EditPage[]
  /** Source page numbers after which a new document begins. */
  splitAfter: number[]
}

export function planFromPages(pages: { number: number; rotation?: number; blank?: boolean }[]): PagePlan {
  return {
    pages: pages.map((p) => ({
      source: p.number,
      rotate: ((p.rotation ?? 0) % 360 + 360) % 360,
      blank: !!p.blank,
    })),
    splitAfter: [],
  }
}

function settle(pages: EditPage[], splitAfter: number[]): PagePlan {
  const live = new Set(pages.map((p) => p.source))
  const last = pages[pages.length - 1]?.source
  return { pages, splitAfter: splitAfter.filter((s) => live.has(s) && s !== last) }
}

export function rotatePage(plan: PagePlan, index: number, delta = 90): PagePlan {
  return {
    ...plan,
    pages: plan.pages.map((p, i) => (i === index ? { ...p, rotate: (p.rotate + delta + 360) % 360 } : p)),
  }
}

export function deletePage(plan: PagePlan, index: number): PagePlan {
  return settle(
    plan.pages.filter((_, i) => i !== index),
    plan.splitAfter,
  )
}

export function movePage(plan: PagePlan, from: number, to: number): PagePlan {
  if (from === to || from < 0 || to < 0 || from >= plan.pages.length || to >= plan.pages.length) return plan
  const pages = [...plan.pages]
  const [item] = pages.splice(from, 1)
  if (!item) return plan
  pages.splice(to, 0, item)
  return settle(pages, plan.splitAfter)
}

export function toggleSplit(plan: PagePlan, index: number): PagePlan {
  const page = plan.pages[index]
  if (!page || index >= plan.pages.length - 1) return plan
  const on = plan.splitAfter.includes(page.source)
  const splitAfter = on ? plan.splitAfter.filter((s) => s !== page.source) : [...plan.splitAfter, page.source]
  return { ...plan, splitAfter }
}

/** Join this page with the following one by removing the split that follows it. */
export function mergeWithNext(plan: PagePlan, index: number): PagePlan {
  const page = plan.pages[index]
  if (!page) return plan
  return { ...plan, splitAfter: plan.splitAfter.filter((s) => s !== page.source) }
}

/**
 * 1-based start pages of each output document, in the edited order.
 * Empty when the plan does not split the document.
 */
export function splitStarts(plan: PagePlan): number[] {
  const starts: number[] = []
  for (let i = 0; i < plan.pages.length - 1; i++) {
    if (plan.splitAfter.includes(plan.pages[i]!.source)) starts.push(i + 2)
  }
  return starts.length ? [1, ...starts] : []
}

export function toEdits(plan: PagePlan): { source: number; rotate?: number }[] {
  return plan.pages.map((p) => (p.rotate ? { source: p.source, rotate: p.rotate } : { source: p.source }))
}

export function isDirty(plan: PagePlan, original: PagePlan): boolean {
  if (plan.splitAfter.length) return true
  if (plan.pages.length !== original.pages.length) return true
  return plan.pages.some((p, i) => {
    const o = original.pages[i]
    return !o || p.source !== o.source || p.rotate !== o.rotate
  })
}

/** A blank page with content on both sides is a separator, not a page to keep. */
export function hasBlankSeparators(plan: PagePlan): boolean {
  return plan.pages.some((p, i) => {
    if (!p.blank) return false
    const before = plan.pages.slice(0, i).some((q) => !q.blank)
    const after = plan.pages.slice(i + 1).some((q) => !q.blank)
    return before && after
  })
}

/** Drop blank separators and start a new document after each blank run. */
export function applyBlankSuggestion(plan: PagePlan): PagePlan {
  const pages: EditPage[] = []
  const splitAfter: number[] = []
  let pending = false
  for (const p of plan.pages) {
    if (p.blank) {
      if (pages.length) pending = true
      continue
    }
    if (pending) {
      splitAfter.push(pages[pages.length - 1]!.source)
      pending = false
    }
    pages.push({ ...p })
  }
  return settle(pages, splitAfter)
}
