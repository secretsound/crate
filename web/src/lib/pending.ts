/** Ids hidden while a delete waits out its undo window, so refetches don't resurrect them. */
export const pendingDeletes = new Set<string>()

export function withoutPending<T extends { id: string }>(items: T[]): T[] {
  return pendingDeletes.size ? items.filter((i) => !pendingDeletes.has(i.id)) : items
}
