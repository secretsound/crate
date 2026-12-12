/** The full address of a share link given the server-relative path it returned. */
export function shareUrl(path: string): string {
  return new URL(path, window.location.origin).toString()
}
