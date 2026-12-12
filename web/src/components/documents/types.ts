export interface CardLookups {
  correspondentName?: string
  tags?: { id: string; name: string; color: string }[]
}

export interface PickerOption {
  id: string
  label: string
  hint?: string
  color?: string
  depth?: number
}

export interface Facet {
  value: string
  label: string
  count: number
  color?: string
  active: boolean
}
