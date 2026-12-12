import { Building2, Car, Circle, House, PawPrint, User } from '@lucide/vue'
import type { Component } from 'vue'
import type { Document, Entity, EntityType, ID } from '@/api'
import type { PickerOption } from '@/components/documents/types'
import { safeColor } from './palette'

export const ENTITY_TYPES: EntityType[] = ['person', 'pet', 'vehicle', 'property', 'organization', 'other']

const ICONS: Record<EntityType, Component> = {
  person: User,
  pet: PawPrint,
  vehicle: Car,
  property: House,
  organization: Building2,
  other: Circle,
}

export function entityIcon(type: EntityType | string | undefined): Component {
  return ICONS[type as EntityType] ?? User
}

export function isEntityType(value: unknown): value is EntityType {
  return typeof value === 'string' && (ENTITY_TYPES as string[]).includes(value)
}

/** Entity ids of a document; servers before entities only send personIds. */
export function docEntityIds(doc: Pick<Document, 'entityIds' | 'personIds'>): ID[] {
  return doc.entityIds ?? doc.personIds ?? []
}

/** Picker rows for entities, with the type icon and type name as a hint. */
export function entityOptions(list: Entity[], typeLabel?: (type: EntityType) => string): PickerOption[] {
  return list.map((e) => ({
    id: e.id,
    label: e.name,
    color: safeColor(e.color),
    icon: entityIcon(e.type),
    hint: typeLabel && e.type !== 'person' ? typeLabel(e.type) : undefined,
  }))
}

/**
 * Entity ids from URL values: repeated `entity=` params and comma lists, with
 * the legacy `person=` values appended. Duplicates and blanks are dropped.
 */
export function parseEntityParams(entity: readonly string[], person: readonly string[] = []): ID[] {
  const out: ID[] = []
  for (const raw of [...entity, ...person]) {
    for (const part of raw.split(',')) {
      const id = part.trim()
      if (id && !out.includes(id)) out.push(id)
    }
  }
  return out
}

/** Whether a document is about every entity in `required`. */
export function hasAllEntities(doc: Pick<Document, 'entityIds' | 'personIds'>, required: readonly ID[]): boolean {
  const ids = docEntityIds(doc)
  return required.every((id) => ids.includes(id))
}
