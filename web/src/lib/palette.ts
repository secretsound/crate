/** Curated tag colors. Shown as a dot + soft tint, text stays neutral so contrast is always AA. */
export const TAG_COLORS = [
  { id: 'slate', hex: '#64748b' },
  { id: 'red', hex: '#ef4444' },
  { id: 'orange', hex: '#f97316' },
  { id: 'amber', hex: '#eab308' },
  { id: 'green', hex: '#22c55e' },
  { id: 'teal', hex: '#14b8a6' },
  { id: 'blue', hex: '#3b82f6' },
  { id: 'indigo', hex: '#6366f1' },
  { id: 'violet', hex: '#a855f7' },
  { id: 'pink', hex: '#ec4899' },
] as const

export type TagColorId = (typeof TAG_COLORS)[number]['id']

export const DEFAULT_TAG_COLOR = TAG_COLORS[7].hex

export function tagColorName(hex: string): TagColorId | null {
  return TAG_COLORS.find((c) => c.hex.toLowerCase() === hex.toLowerCase())?.id ?? null
}

/** Any valid hex is accepted from the server; fall back to slate otherwise. */
export function safeColor(color: string | null | undefined): string {
  return color && /^#[0-9a-f]{3,8}$/i.test(color) ? color : TAG_COLORS[0].hex
}

export const ACCENTS = ['indigo', 'blue', 'violet', 'teal', 'rose', 'orange'] as const
export type Accent = (typeof ACCENTS)[number]

/** Swatch preview colors for the accent picker (match --primary in main.css). */
export const ACCENT_SWATCH: Record<Accent, string> = {
  indigo: 'oklch(0.511 0.262 276.97)',
  blue: 'oklch(0.546 0.245 262.88)',
  violet: 'oklch(0.541 0.281 293.01)',
  teal: 'oklch(0.511 0.096 186.39)',
  rose: 'oklch(0.586 0.253 17.59)',
  orange: 'oklch(0.553 0.195 38.4)',
}

/** Muted, deterministic colors for avatars/initials. */
export function hashHue(input: string): number {
  let h = 0
  for (let i = 0; i < input.length; i++) h = (h * 31 + input.charCodeAt(i)) >>> 0
  return h % 360
}
