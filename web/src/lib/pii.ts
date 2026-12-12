import type { PiiBox, PiiFinding, RedactRegion } from '@/api/smart'

/** Boxes to blur in the preview, keyed by 1-based page number. */
export function boxesByPage(findings: PiiFinding[]): Record<number, PiiBox[]> {
  const out: Record<number, PiiBox[]> = {}
  for (const f of findings) {
    if (f.page < 1) continue
    ;(out[f.page] ??= []).push(...f.boxes)
  }
  return out
}

/** The redaction request for the chosen findings. Findings without a position are skipped. */
export function redactRegions(findings: PiiFinding[]): RedactRegion[] {
  return findings.flatMap((f) => (f.page < 1 ? [] : f.boxes.map((b) => ({ page: f.page, x: b.x, y: b.y, w: b.w, h: b.h }))))
}

/** How many findings of each kind, in a stable order. */
export function countByKind(findings: PiiFinding[]): { kind: PiiFinding['kind']; n: number }[] {
  const order: PiiFinding['kind'][] = ['ssn', 'card', 'iban', 'passport', 'phone', 'email']
  return order.map((kind) => ({ kind, n: findings.filter((f) => f.kind === kind).length })).filter((c) => c.n > 0)
}
