import { config } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { i18n } from '@/i18n'

config.global.plugins = [i18n, createPinia()]

if (typeof window !== 'undefined' && !window.matchMedia) {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }) as MediaQueryList
}
