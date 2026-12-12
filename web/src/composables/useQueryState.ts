import { computed, type WritableComputedRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'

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
