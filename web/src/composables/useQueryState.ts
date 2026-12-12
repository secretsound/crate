import { computed, type WritableComputedRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { parseEntityParams } from '@/lib/entities'

/** Every value of a repeated URL query param. */
export function useQueryParams(name: string): WritableComputedRef<string[]> {
  const route = useRoute()
  const router = useRouter()
  return computed({
    get: () => {
      const v = route.query[name]
      if (Array.isArray(v)) return v.filter((item): item is string => typeof item === 'string' && item !== '')
      return typeof v === 'string' && v !== '' ? [v] : []
    },
    set: (value) => {
      const query = { ...route.query }
      if (!value.length) delete query[name]
      else if (value.length === 1 && value[0]) query[name] = value[0]
      else query[name] = value
      void router.replace({ query })
    },
  })
}

/** A string URL query param as a ref; setting it replaces history (no back-button spam). */
export function useQueryParam(name: string): WritableComputedRef<string | undefined> {
  const route = useRoute()
  const router = useRouter()
  return computed({
    get: () => {
      const v = route.query[name]
      return typeof v === 'string' && v !== '' ? v : undefined
    },
    set: (value) => {
      const query = { ...route.query }
      if (value === undefined || value === '') delete query[name]
      else query[name] = value
      void router.replace({ query })
    },
  })
}

/** Entity filter ids from repeated `entity=` params (legacy `person=` is read and dropped on write). */
export function useEntityParam(): WritableComputedRef<string[]> {
  const route = useRoute()
  const router = useRouter()
  const entity = useQueryParams('entity')
  const person = useQueryParams('person')
  return computed({
    get: () => parseEntityParams(entity.value, person.value),
    set: (value) => {
      const query = { ...route.query }
      delete query.person
      if (!value.length) delete query.entity
      else if (value.length === 1 && value[0]) query.entity = value[0]
      else query.entity = value
      void router.replace({ query })
    },
  })
}
