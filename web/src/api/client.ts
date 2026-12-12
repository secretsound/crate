import { BASE_PATH } from '@/lib/base'
import type { ApiErrorBody } from './types'

export const API_BASE = `${BASE_PATH}/api/v1`

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }

  get isUnauthorized() {
    return this.status === 401
  }

  get isNotFound() {
    return this.status === 404
  }
}

export type QueryValue = string | number | boolean | null | undefined
export type Query = Record<string, QueryValue | readonly QueryValue[]>

export interface RequestOptions {
  query?: Query
  body?: unknown
  signal?: AbortSignal
  /** Don't fire the global unauthorized handler on 401 (used by auth probes). */
  silent401?: boolean
}

type Fetcher = (input: string, init: RequestInit) => Promise<Response>

let fetcher: Fetcher = (input, init) => fetch(input, init)
let unauthorizedHandler: (() => void) | null = null

/** Swap the network layer (tests). */
export function setFetcher(fn: Fetcher) {
  fetcher = fn
}

export function onUnauthorized(handler: (() => void) | null) {
  unauthorizedHandler = handler
}

/** Builds `/api/v1/path?query`, skipping empty values. */
export function apiUrl(path: string, query?: Query): string {
  const url = API_BASE + (path.startsWith('/') ? path : `/${path}`)
  if (!query) return url
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    const list = Array.isArray(value) ? value : [value]
    for (const item of list) {
      if (item === undefined || item === null || item === '' || item === false) continue
      params.append(key, String(item))
    }
  }
  const qs = params.toString()
  return qs ? `${url}?${qs}` : url
}

export const baseHeaders: Readonly<Record<string, string>> = {
  'X-Requested-With': 'crate',
  Accept: 'application/json',
}

export async function parseError(res: Response): Promise<ApiError> {
  let code = `http_${res.status}`
  let message = res.statusText || 'Request failed'
  try {
    const data = (await res.json()) as Partial<ApiErrorBody>
    if (data?.error) {
      code = data.error.code || code
      message = data.error.message || message
    }
  } catch {
    // non-JSON error body
  }
  return new ApiError(res.status, code, message)
}

export async function request<T>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...baseHeaders }
  let body: BodyInit | undefined
  if (opts.body instanceof FormData) {
    body = opts.body
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(opts.body)
  }

  let res: Response
  try {
    res = await fetcher(apiUrl(path, opts.query), {
      method,
      headers,
      body,
      credentials: 'include',
      signal: opts.signal,
    })
  } catch (err) {
    if ((err as Error)?.name === 'AbortError') throw err
    throw new ApiError(0, 'network_error', (err as Error)?.message || 'Network error')
  }

  if (!res.ok) {
    const error = await parseError(res)
    if (error.isUnauthorized && !opts.silent401) unauthorizedHandler?.()
    throw error
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export const http = {
  get: <T>(path: string, opts?: RequestOptions) => request<T>('GET', path, opts),
  post: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('POST', path, { ...opts, body }),
  put: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('PUT', path, { ...opts, body }),
  patch: <T>(path: string, body?: unknown, opts?: RequestOptions) => request<T>('PATCH', path, { ...opts, body }),
  delete: <T = void>(path: string, opts?: RequestOptions) => request<T>('DELETE', path, opts),
}
