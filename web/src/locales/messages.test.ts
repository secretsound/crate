import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import en from './en.json'

type Tree = { [key: string]: string | Tree }

function leaves(tree: Tree, prefix = ''): string[] {
  return Object.entries(tree).flatMap(([k, v]) => (typeof v === 'string' ? [`${prefix}${k}`] : leaves(v, `${prefix}${k}.`)))
}

// A message that vue-i18n cannot compile (a bare "@", "|" or "{" in the wrong place) throws
// only when it is first shown, which no static check catches.
describe('en.json messages', () => {
  it('every capture message compiles', () => {
    const errors: string[] = []
    const i18n = createI18n({
      legacy: false,
      locale: 'en',
      messages: { en },
      missingWarn: false,
      fallbackWarn: false,
      warnHtmlMessage: false,
      missing: () => '',
    })
    const args = { n: 2, count: 2, labels: 2, pages: 1 }
    for (const key of leaves({ capture: (en as Tree).capture } as Tree)) {
      try {
        const out = i18n.global.t(key, args, 2)
        // vue-i18n returns the key when a message fails to compile.
        if (out === key) errors.push(key)
      } catch (err) {
        errors.push(`${key}: ${(err as Error).message}`)
      }
    }
    expect(errors).toEqual([])
  })
})

describe('message compile check', () => {
  it('notices a bare @ (a linked-message reference)', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: { bad: 'Ask @BotFather' } }, missingWarn: false, fallbackWarn: false })
    let failed = false
    try {
      failed = i18n.global.t('bad') === 'bad'
    } catch {
      failed = true
    }
    expect(failed).toBe(true)
  })
})
