import type { Component } from 'vue'

export interface CardLookups {
  correspondentName?: string
  tags?: { id: string; name: string; color: string }[]
}

export interface PickerOption {
  id: string
  label: string
  hint?: string
  color?: string
  /** Shown instead of the color dot, tinted with color when set. */
  icon?: Component
  depth?: number
}

export interface Facet {
  value: string
  label: string
  count: number
  color?: string
  active: boolean
}
