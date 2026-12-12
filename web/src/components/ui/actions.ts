import type { Component } from 'vue'

export interface MenuAction {
  id: string
  label: string
  icon?: Component
  shortcut?: string
  destructive?: boolean
  disabled?: boolean
  separatorBefore?: boolean
  onSelect: () => void
}

export interface SegmentOption<V extends string> {
  value: V
  label: string
  icon?: Component
  disabled?: boolean
  hint?: string
}
