import type { LogEntry, SystemConfig, SystemConfigWrite } from '@/api'

export const SCHEDULE_PRESETS = ['daily', 'weekly', 'monthly'] as const
export type SchedulePreset = (typeof SCHEDULE_PRESETS)[number]

/** "custom" stands for any 5-field cron expression. */
export function scheduleKind(schedule: string): SchedulePreset | 'custom' {
  const s = schedule.trim().toLowerCase()
  return (SCHEDULE_PRESETS as readonly string[]).includes(s) ? (s as SchedulePreset) : 'custom'
}

/** A loose check that matches what the server accepts: five space separated fields. */
export function looksLikeCron(expr: string): boolean {
  const parts = expr.trim().split(/\s+/)
  return parts.length === 5 && parts.every((p) => /^[\d*/,\-A-Za-z]+$/.test(p))
}

/** Turns what the server returned into what it accepts back, optionally changing parts. */
export function configToWrite(cfg: SystemConfig, patch: Partial<SystemConfigWrite> = {}): SystemConfigWrite {
  return {
    sidecars: { enabled: cfg.sidecars.enabled },
    scrub: { ...cfg.scrub },
    metrics: { enabled: cfg.metrics.enabled },
    updates: { enabled: cfg.updates.enabled },
    proxy: { trustedProxies: [...cfg.proxy.trustedProxies], forwardAuth: { ...cfg.proxy.forwardAuth } },
    ...patch,
  }
}

/** One CIDR or address per line (commas and spaces also separate). */
export function parseProxyList(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

/** Appends new log lines, drops duplicates (by sequence) and keeps the newest `cap`. */
export function mergeLogs(current: LogEntry[], incoming: LogEntry[], cap = 2000): LogEntry[] {
  if (!incoming.length) return current
  const last = current.length ? current[current.length - 1]!.seq : 0
  const fresh = incoming.filter((e) => e.seq > last)
  if (!fresh.length) return current
  const next = current.concat(fresh)
  return next.length > cap ? next.slice(next.length - cap) : next
}

const LEVEL_RANK: Record<string, number> = { DEBUG: 0, INFO: 1, WARN: 2, ERROR: 3 }

/** Whether an entry passes the level and text filters (used for lines arriving over SSE). */
export function logMatches(e: LogEntry, level: string, text: string): boolean {
  if ((LEVEL_RANK[e.level] ?? 1) < (LEVEL_RANK[level.toUpperCase()] ?? 1)) return false
  const q = text.trim().toLowerCase()
  if (!q) return true
  return `${e.msg} ${e.attrs ?? ''}`.toLowerCase().includes(q)
}

export function logLine(e: LogEntry): string {
  return `${e.time} ${e.level} ${e.msg}${e.attrs ? ' ' + e.attrs : ''}`
}

/** Fraction 0..1 of used memory, preferring the container limit when there is one. */
export function memoryShare(rss: number, limit: number, hostTotal: number): number | null {
  const cap = limit > 0 && (hostTotal <= 0 || limit < hostTotal) ? limit : hostTotal
  if (!cap || cap <= 0) return null
  return Math.min(1, rss / cap)
}
