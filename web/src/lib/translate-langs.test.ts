import { describe, expect, it } from 'vitest'
import { defaultTargetLanguage, languageLabel, TRANSLATE_LANGUAGES } from './translate-langs'

describe('translate languages', () => {
  it('defaults to the user locale when it is offered', () => {
    expect(defaultTargetLanguage('de')).toBe('de')
    expect(defaultTargetLanguage('pt-BR')).toBe('pt')
    expect(defaultTargetLanguage('FR_ca')).toBe('fr')
  })

  it('falls back to English for unknown locales', () => {
    expect(defaultTargetLanguage('xx')).toBe('en')
    expect(defaultTargetLanguage('')).toBe('en')
  })

  it('names languages in the UI locale', () => {
    expect(languageLabel('de', 'en')).toBe('German')
    expect(languageLabel('de', 'de')).toBe('Deutsch')
    expect(new Set(TRANSLATE_LANGUAGES).size).toBe(TRANSLATE_LANGUAGES.length)
  })
})
