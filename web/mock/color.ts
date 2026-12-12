import { hashStr } from './rand'

/** Muted accent color derived from a key, as [h, s, l] (s/l in percent). */
export function accentHsl(key: string | null): [number, number, number] {
  if (!key) return [220, 12, 46]
  return [hashStr(key) % 360, 32, 44]
}

export function hslCss([h, s, l]: [number, number, number]): string {
  return `hsl(${h} ${s}% ${l}%)`
}

export function hslToRgb([h, s, l]: [number, number, number]): [number, number, number] {
  const sat = s / 100
  const lig = l / 100
  const k = (n: number) => (n + h / 30) % 12
  const a = sat * Math.min(lig, 1 - lig)
  const f = (n: number) => lig - a * Math.max(-1, Math.min(k(n) - 3, Math.min(9 - k(n), 1)))
  return [f(0), f(8), f(4)]
}
