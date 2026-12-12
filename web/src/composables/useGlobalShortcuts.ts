import { useEventListener } from '@vueuse/core'
import { useRouter } from 'vue-router'
import { useUi } from '@/stores/ui'
import { usePreferences } from '@/stores/preferences'
import { isTypingTarget } from '@/lib/utils'

const GO: Record<string, string> = { h: '/', i: '/inbox', d: '/documents', f: '/folders', t: '/tags', s: '/settings' }

export function useGlobalShortcuts() {
  const ui = useUi()
  const prefs = usePreferences()
  const router = useRouter()
  let pendingG = 0

  useEventListener(window, 'keydown', (e: KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault()
      ui.paletteOpen = !ui.paletteOpen
      return
    }
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return
    if (isTypingTarget(e.target)) return
    // don't fire while a dialog/menu is open
    if (document.querySelector('[role="dialog"][data-state="open"], [role="menu"][data-state="open"]')) return

    const key = e.key
    if (pendingG && Date.now() - pendingG < 1200) {
      pendingG = 0
      const to = GO[key.toLowerCase()]
      if (to) {
        e.preventDefault()
        void router.push(to)
      }
      return
    }
    switch (key) {
      case 'g':
        pendingG = Date.now()
        break
      case '?':
        e.preventDefault()
        ui.shortcutsOpen = true
        break
      case '/':
        e.preventDefault()
        if (router.currentRoute.value.name === 'search') ui.focusSearch()
        else if (window.matchMedia('(max-width: 767px)').matches) void router.push('/search')
        else ui.focusSearch()
        break
      case 'u':
        e.preventDefault()
        ui.openFilePicker()
        break
      case 'n':
        e.preventDefault()
        ui.requestNewFolder()
        break
      case '[':
        e.preventDefault()
        prefs.sidebarCollapsed = !prefs.sidebarCollapsed
        break
    }
  })
}
