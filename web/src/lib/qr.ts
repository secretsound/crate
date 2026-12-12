import qrcode from 'qrcode-generator'

export interface QrMatrix {
  /** Modules per side, without the quiet zone. */
  size: number
  /** SVG path data ("M x y h1 v1 h-1z" per dark module) in module units. */
  path: string
}

/**
 * Encodes text as a QR code (byte mode, error correction M) and returns SVG
 * path data, so labels and cover sheets render crisply at any print size.
 */
export function qrMatrix(text: string, level: 'L' | 'M' | 'Q' | 'H' = 'M'): QrMatrix {
  const qr = qrcode(0, level)
  qr.addData(text, 'Byte')
  qr.make()
  const size = qr.getModuleCount()
  const parts: string[] = []
  for (let y = 0; y < size; y++) {
    let x = 0
    while (x < size) {
      if (!qr.isDark(y, x)) {
        x++
        continue
      }
      let run = 1
      while (x + run < size && qr.isDark(y, x + run)) run++
      parts.push(`M${x} ${y}h${run}v1h-${run}z`)
      x += run
    }
  }
  return { size, path: parts.join('') }
}
