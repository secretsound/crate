import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiUrl, http, onUnauthorized, setFetcher } from './client'

type Call = { url: string; init: RequestInit }

function mockFetch(response: () => Response | Promise<Response>) {
  const calls: Call[] = []
  setFetcher(async (url, init) => {
    calls.push({ url, init })
    return response()
  })
  return calls
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

afterEach(() => {
  onUnauthorized(null)
})

describe('apiUrl', () => {
  it('prefixes the base and drops empty query values', () => {
    expect(apiUrl('documents', { q: 'a b', folderId: 3, unfiled: false, tag: undefined, x: null, y: '' })).toBe(
      '/api/v1/documents?q=a+b&folderId=3',
    )
    expect(apiUrl('/me')).toBe('/api/v1/me')
    expect(apiUrl('/documents', { needsReview: true, field: ['due_date:lte:+30d', 'amount:gte:100'] })).toBe(
      '/api/v1/documents?needsReview=true&field=due_date%3Alte%3A%2B30d&field=amount%3Agte%3A100',
    )
  })
})

describe('request', () => {
  it('sends CSRF header, credentials and JSON body', async () => {
    const calls = mockFetch(() => json({ id: 1 }))
    const result = await http.patch<{ id: number }>('/documents/1', { title: 'Hi' })
    expect(result).toEqual({ id: 1 })
    const { url, init } = calls[0]!
    expect(url).toBe('/api/v1/documents/1')
    expect(init.method).toBe('PATCH')
    expect(init.credentials).toBe('include')
    expect(init.headers).toMatchObject({ 'X-Requested-With': 'crate', 'Content-Type': 'application/json' })
    expect(init.body).toBe('{"title":"Hi"}')
  })

  it('passes FormData through without a JSON content type', async () => {
    const calls = mockFetch(() => new Response(null, { status: 204 }))
    const form = new FormData()
    form.append('a', '1')
    expect(await http.post('/x', form)).toBeUndefined()
    expect(calls[0]!.init.body).toBe(form)
    expect(calls[0]!.init.headers).not.toHaveProperty('Content-Type')
  })

  it('maps error bodies to ApiError', async () => {
    mockFetch(() => json({ error: { code: 'not_found', message: 'No such document' } }, 404))
    const err = await http.get('/documents/9').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 404, code: 'not_found', message: 'No such document', isNotFound: true })
  })

  it('falls back for non-JSON errors and network failures', async () => {
    mockFetch(() => new Response('boom', { status: 502, statusText: 'Bad Gateway' }))
    await expect(http.get('/x')).rejects.toMatchObject({ status: 502, code: 'http_502', message: 'Bad Gateway' })

    setFetcher(() => Promise.reject(new TypeError('Failed to fetch')))
    await expect(http.get('/x')).rejects.toMatchObject({ status: 0, code: 'network_error' })
  })

  it('fires the unauthorized handler unless silenced', async () => {
    const handler = vi.fn()
    onUnauthorized(handler)
    mockFetch(() => json({ error: { code: 'unauthorized', message: 'Login required' } }, 401))
    await expect(http.get('/me', { silent401: true })).rejects.toMatchObject({ isUnauthorized: true })
    expect(handler).not.toHaveBeenCalled()
    await expect(http.get('/stats')).rejects.toBeInstanceOf(ApiError)
    expect(handler).toHaveBeenCalledOnce()
  })
})
