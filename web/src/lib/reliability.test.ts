import { describe, expect, it } from 'vitest'
import type { LogEntry, SystemConfig } from '@/api'
import { configToWrite, logMatches, looksLikeCron, memoryShare, mergeLogs, parseProxyList, scheduleKind } from './reliability'

const entry = (seq: number, level = 'INFO', msg = 'm'): LogEntry => ({ seq, time: '2026-01-01T00:00:00Z', level, msg })

describe('schedules', () => {
  it('detects presets and custom cron', () => {
    expect(scheduleKind('weekly')).toBe('weekly')
    expect(scheduleKind(' Daily ')).toBe('daily')
    expect(scheduleKind('0 3 * * 1')).toBe('custom')
  })
  it('recognises five field cron expressions', () => {
    expect(looksLikeCron('0 3 * * 1')).toBe(true)
    expect(looksLikeCron('*/15 * * * *')).toBe(true)
    expect(looksLikeCron('0 3 * *')).toBe(false)
    expect(looksLikeCron('every day')).toBe(false)
  })
})

describe('configToWrite', () => {
  const cfg: SystemConfig = {
    sidecars: { enabled: true },
    scrub: { enabled: true, schedule: 'weekly', rateMbps: 0 },
    metrics: { enabled: true, tokenSet: true },
    updates: { enabled: false },
    proxy: {
      trustedProxies: ['10.0.0.0/8'],
      forwardAuth: { enabled: false, userHeader: 'Remote-User', emailHeader: 'Remote-Email', groupsHeader: 'Remote-Groups', autoProvision: false, adminGroup: '' },
    },
    detected: { remoteAddr: '1.2.3.4', client: '1.2.3.4', trusted: false, https: false, host: 'x' },
  }
  it('keeps values, never sends the token and copies arrays', () => {
    const out = configToWrite(cfg)
    expect(out.metrics).toEqual({ enabled: true })
    expect(out.proxy.trustedProxies).toEqual(['10.0.0.0/8'])
    expect(out.proxy.trustedProxies).not.toBe(cfg.proxy.trustedProxies)
  })
  it('applies a patch', () => {
    expect(configToWrite(cfg, { updates: { enabled: true } }).updates.enabled).toBe(true)
  })
})

describe('parseProxyList', () => {
  it('splits on lines, commas and spaces', () => {
    expect(parseProxyList('10.0.0.0/8\n 172.16.0.1, ::1 \n\n')).toEqual(['10.0.0.0/8', '172.16.0.1', '::1'])
    expect(parseProxyList('')).toEqual([])
  })
})

describe('logs', () => {
  it('merges by sequence and caps the list', () => {
    const a = [entry(1), entry(2)]
    expect(mergeLogs(a, [entry(2), entry(3)]).map((e) => e.seq)).toEqual([1, 2, 3])
    expect(mergeLogs(a, [entry(1)])).toBe(a)
    expect(mergeLogs([entry(1), entry(2), entry(3)], [entry(4)], 3).map((e) => e.seq)).toEqual([2, 3, 4])
  })
  it('filters by level and text', () => {
    expect(logMatches(entry(1, 'DEBUG'), 'info', '')).toBe(false)
    expect(logMatches(entry(1, 'ERROR'), 'warn', '')).toBe(true)
    expect(logMatches({ ...entry(1), msg: 'Backup finished' }, 'info', 'backup')).toBe(true)
    expect(logMatches({ ...entry(1), attrs: 'run=abc' }, 'info', 'abc')).toBe(true)
    expect(logMatches(entry(1), 'info', 'zzz')).toBe(false)
  })
})

describe('memoryShare', () => {
  it('prefers a container limit below the host memory', () => {
    expect(memoryShare(50, 100, 1000)).toBe(0.5)
    expect(memoryShare(50, 0, 200)).toBe(0.25)
    expect(memoryShare(50, 0, 0)).toBeNull()
    expect(memoryShare(500, 100, 0)).toBe(1)
  })
})
