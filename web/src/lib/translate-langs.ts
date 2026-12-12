/** Languages offered in the Translate menu (BCP 47 primary codes). */
export const TRANSLATE_LANGUAGES = ['en', 'de', 'fr', 'es', 'it', 'pt', 'nl', 'pl', 'sv', 'da', 'nb', 'fi', 'cs', 'tr', 'ru', 'uk', 'ar', 'hi', 'zh', 'ja', 'ko'] as const

/** The translation target to preselect for a UI locale such as "en-GB". */
export function defaultTargetLanguage(locale: string): string {
  const base = locale.split(/[-_]/)[0]?.toLowerCase() ?? ''
  return (TRANSLATE_LANGUAGES as readonly string[]).includes(base) ? base : 'en'
}

/** A language's name in the UI locale, falling back to its code. */
export function languageLabel(code: string, locale: string): string {
  try {
    const name = new Intl.DisplayNames([locale], { type: 'language' }).of(code)
    if (name) return name.charAt(0).toLocaleUpperCase(locale) + name.slice(1)
  } catch {
    /* an unknown locale or code */
  }
  return code
}
