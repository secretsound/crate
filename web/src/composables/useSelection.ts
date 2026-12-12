import { computed, ref, watch, type Ref } from 'vue'
import type { ID } from '@/api'

export interface SelectionModifiers {
  shiftKey?: boolean
  ctrlKey?: boolean
  metaKey?: boolean
}

/**
 * File-manager style multi-select over an ordered list of ids:
 * click = select one, ctrl/cmd+click = toggle, shift+click = range from anchor.
 */
export function useSelection(order: Ref<ID[]>) {
  const selected = ref<Set<ID>>(new Set())
  const anchor = ref<ID | null>(null)

  const count = computed(() => selected.value.size)
  const ids = computed(() => order.value.filter((id) => selected.value.has(id)))
  const allSelected = computed(() => order.value.length > 0 && order.value.every((id) => selected.value.has(id)))
  const someSelected = computed(() => count.value > 0 && !allSelected.value)

  // drop ids that disappeared (moved, deleted)
  watch(order, (list) => {
    if (!selected.value.size) return
    const present = new Set(list)
    const next = new Set([...selected.value].filter((id) => present.has(id)))
    if (next.size !== selected.value.size) selected.value = next
  })

  function isSelected(id: ID) {
    return selected.value.has(id)
  }

  function set(next: Iterable<ID>) {
    selected.value = new Set(next)
  }

  function toggle(id: ID) {
    const next = new Set(selected.value)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    selected.value = next
    anchor.value = id
  }

  function range(from: ID, to: ID): ID[] {
    const a = order.value.indexOf(from)
    const b = order.value.indexOf(to)
    if (a < 0 || b < 0) return [to]
    const [lo, hi] = a < b ? [a, b] : [b, a]
    return order.value.slice(lo, hi + 1)
  }

  /** Handles a click with modifiers. Returns true if the click changed the selection. */
  function click(id: ID, e: SelectionModifiers = {}): boolean {
    const additive = e.ctrlKey || e.metaKey
    if (e.shiftKey && anchor.value) {
      const span = range(anchor.value, id)
      set(additive ? [...selected.value, ...span] : span)
      return true
    }
    if (additive) {
      toggle(id)
      return true
    }
    if (selected.value.size > 0) {
      // in selection mode, plain clicks toggle
      toggle(id)
      return true
    }
    return false
  }

  /** Right-click: keep the selection if the item is part of it, otherwise select just it. */
  function focusFor(id: ID) {
    if (!selected.value.has(id)) {
      set([id])
      anchor.value = id
    }
  }

  function selectOnly(id: ID) {
    set([id])
    anchor.value = id
  }

  function selectAll() {
    set(order.value)
  }

  function clear() {
    if (selected.value.size) selected.value = new Set()
    anchor.value = null
  }

  return { selected, count, ids, allSelected, someSelected, isSelected, toggle, click, focusFor, selectOnly, selectAll, clear }
}

export type Selection = ReturnType<typeof useSelection>
