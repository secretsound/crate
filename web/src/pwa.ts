import { ref } from 'vue'
import { toast } from 'vue-sonner'
import { i18n } from './i18n'

/** `beforeinstallprompt` event, captured so the UI can offer an Install button. */
interface InstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

export const installPrompt = ref<InstallPromptEvent | null>(null)
export const isStandalone = ref(
  typeof window !== 'undefined' &&
    (window.matchMedia?.('(display-mode: standalone)').matches ||
      (navigator as Navigator & { standalone?: boolean }).standalone === true),
)

if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    installPrompt.value = e as InstallPromptEvent
  })
  window.addEventListener('appinstalled', () => {
    installPrompt.value = null
    isStandalone.value = true
  })
}

export async function promptInstall(): Promise<boolean> {
  const evt = installPrompt.value
  if (!evt) return false
  await evt.prompt()
  const choice = await evt.userChoice
  installPrompt.value = null
  return choice.outcome === 'accepted'
}

export function registerServiceWorker() {
  if (import.meta.env.DEV || __CRATE_MOCK__ || !('serviceWorker' in navigator)) return
  void import('virtual:pwa-register').then(({ registerSW }) => {
    const update = registerSW({
      onNeedRefresh() {
        const t = i18n.global.t
        toast(t('toasts.updateAvailable'), {
          duration: Infinity,
          action: { label: t('toasts.reload'), onClick: () => void update(true) },
        })
      },
    })
  })
}
