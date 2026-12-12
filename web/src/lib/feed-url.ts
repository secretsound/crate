/** Absolute https/http URL of a server-relative feed path. */
export function absoluteUrl(path: string, origin = typeof window !== 'undefined' ? window.location.origin : ''): string {
  return origin + path
}

/** webcal:// variant that calendar apps open as a subscription. */
export function webcalUrl(path: string, origin = typeof window !== 'undefined' ? window.location.origin : ''): string {
  return absoluteUrl(path, origin).replace(/^https?:\/\//, 'webcal://')
}
