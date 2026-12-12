import { createSharedComposable, useMediaQuery } from '@vueuse/core'

export const useIsMobile = createSharedComposable(() => useMediaQuery('(max-width: 767px)'))
