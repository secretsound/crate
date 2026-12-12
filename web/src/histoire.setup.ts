import { defineSetupVue3 } from '@histoire/plugin-vue'
import { VueQueryPlugin } from '@tanstack/vue-query'
import { createPinia } from 'pinia'
import { TooltipProvider } from 'reka-ui'
import { defineComponent, h } from 'vue'
import { i18n } from './i18n'
import { queryClient } from './queries/client'
import './styles/main.css'

const StoryFrame = defineComponent((_, { slots }) => {
  return () => h(TooltipProvider, null, () => h('div', { class: 'p-6 text-foreground' }, slots.default?.()))
})

export const setupVue3 = defineSetupVue3(({ app, addWrapper }) => {
  app.use(createPinia()).use(i18n).use(VueQueryPlugin, { queryClient })
  addWrapper(StoryFrame)
})
