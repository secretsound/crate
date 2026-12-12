import { computed, ref } from 'vue'
import { ApiError } from '@/api'

/**
 * Re-authentication for sensitive documents. The server is the authority
 * (a session counts as fresh for about five minutes after a password or
 * passkey confirmation); this only mirrors it so the UI knows when to ask.
 */
const until = ref(0)
/** Bumps whenever freshness changes so thumbnails and previews reload. */
export const reauthEpoch = ref(0)
export const reauthOpen = ref(false)

const clock = ref(Date.now())
if (typeof window !== 'undefined') window.setInterval(() => (clock.value = Date.now()), 5_000)

let waiting: ((ok: boolean) => void)[] = []

export function useReauthState() {
  const fresh = computed(() => clock.value < until.value)
  return { fresh, until, epoch: reauthEpoch }
}

export function markFresh(validUntil?: string) {
  until.value = validUntil ? new Date(validUntil).getTime() : Date.now() + 5 * 60_000
  reauthEpoch.value++
  settle(true)
}

export function markStale() {
  if (until.value !== 0) reauthEpoch.value++
  until.value = 0
}

function settle(ok: boolean) {
  const list = waiting
  waiting = []
  for (const fn of list) fn(ok)
}

/** Opens the confirmation dialog; resolves true once the user confirmed. */
export function requestReauth(): Promise<boolean> {
  if (Date.now() < until.value) return Promise.resolve(true)
  reauthOpen.value = true
  return new Promise((resolve) => waiting.push(resolve))
}

export function cancelReauth() {
  reauthOpen.value = false
  settle(false)
}

export function isReauthError(err: unknown): boolean {
  return err instanceof ApiError && err.code === 'reauth_required'
}

/** Runs fn; if the server asks for re-authentication, prompts and retries once. */
export async function withReauth<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn()
  } catch (err) {
    if (!isReauthError(err)) throw err
    markStale()
    if (!(await requestReauth())) throw err
    return fn()
  }
}

/** Click guard for plain download links to sensitive documents: re-auth, then replay the click. */
export async function guardDownloadClick(e: MouseEvent, sensitive: boolean) {
  if (!sensitive || Date.now() < until.value) return
  e.preventDefault()
  const a = e.currentTarget as HTMLAnchorElement
  if (await requestReauth()) a.click()
}
