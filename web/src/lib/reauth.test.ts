import { beforeEach, describe, expect, it } from 'vitest'
import { ApiError } from '@/api'
import { cancelReauth, isReauthError, markFresh, markStale, reauthOpen, requestReauth, withReauth } from './reauth'

describe('reauth', () => {
  beforeEach(() => {
    markStale()
    cancelReauth()
  })

  it('resolves immediately while the session is fresh', async () => {
    markFresh(new Date(Date.now() + 60_000).toISOString())
    await expect(requestReauth()).resolves.toBe(true)
    expect(reauthOpen.value).toBe(false)
  })

  it('opens the dialog when stale and resolves once confirmed', async () => {
    const p = requestReauth()
    expect(reauthOpen.value).toBe(true)
    markFresh()
    await expect(p).resolves.toBe(true)
  })

  it('resolves false when the dialog is cancelled', async () => {
    const p = requestReauth()
    cancelReauth()
    await expect(p).resolves.toBe(false)
    expect(reauthOpen.value).toBe(false)
  })

  it('recognises the reauth_required error code', () => {
    expect(isReauthError(new ApiError(403, 'reauth_required', 'x'))).toBe(true)
    expect(isReauthError(new ApiError(403, 'forbidden', 'x'))).toBe(false)
    expect(isReauthError(new Error('x'))).toBe(false)
  })

  it('withReauth retries once after confirmation', async () => {
    let calls = 0
    const run = withReauth(async () => {
      calls++
      if (calls === 1) throw new ApiError(403, 'reauth_required', 'confirm')
      return 'ok'
    })
    await Promise.resolve()
    await Promise.resolve()
    markFresh()
    await expect(run).resolves.toBe('ok')
    expect(calls).toBe(2)
  })

  it('withReauth rethrows when the user cancels', async () => {
    const run = withReauth(async () => {
      throw new ApiError(403, 'reauth_required', 'confirm')
    })
    await Promise.resolve()
    await Promise.resolve()
    cancelReauth()
    await expect(run).rejects.toBeInstanceOf(ApiError)
  })

  it('withReauth does not swallow other errors', async () => {
    await expect(
      withReauth(async () => {
        throw new ApiError(500, 'internal', 'boom')
      }),
    ).rejects.toMatchObject({ code: 'internal' })
    expect(reauthOpen.value).toBe(false)
  })
})
