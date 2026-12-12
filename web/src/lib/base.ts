/**
 * URL prefix the server is mounted under (CRATE_BASE_PATH), e.g. "/crate".
 * The server injects it into index.html; empty when served at the root.
 */
export const BASE_PATH: string = (
  (typeof window !== 'undefined' && window.__CRATE_BASE_PATH__) ||
  ''
).replace(/\/+$/, '')
