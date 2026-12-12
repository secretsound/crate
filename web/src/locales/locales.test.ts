import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import en from './en.json'

const SRC = resolve(__dirname, '..')

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name)
    if (statSync(path).isDirectory()) return sourceFiles(path)
    return /\.(vue|ts)$/.test(name) && !name.endsWith('.test.ts') && !name.endsWith('.story.vue') ? [path] : []
  })
}

function has(obj: unknown, key: string): boolean {
  let cur: unknown = obj
  for (const part of key.split('.')) {
    if (typeof cur !== 'object' || cur === null || !(part in cur)) return false
    cur = (cur as Record<string, unknown>)[part]
  }
  return typeof cur === 'string'
}

describe('en.json', () => {
  it('defines every static key used in the source', () => {
    const missing = new Set<string>()
    const pattern = /\b(?:t|\$t|te)\(\s*'([a-zA-Z][\w]*(?:\.[\w]+)+)'/g
    for (const file of sourceFiles(SRC)) {
      for (const m of readFileSync(file, 'utf8').matchAll(pattern)) {
        if (!has(en, m[1]!)) missing.add(`${m[1]} (${file.slice(SRC.length + 1)})`)
      }
    }
    expect([...missing]).toEqual([])
  })
})
