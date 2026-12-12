import { createApp } from 'vue'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import App from './App.vue'
import { router } from './router'
import { i18n } from './i18n'
import { queryClient } from './queries/client'
import { qk } from './queries/keys'
import { onUnauthorized } from './api'
import { registerServiceWorker } from './pwa'
import './styles/main.css'

const app = createApp(App)
app.use(createPinia())
app.use(i18n)
app.use(VueQueryPlugin, { queryClient })
app.use(router)

onUnauthorized(() => {
  queryClient.setQueryData(qk.me, undefined)
  queryClient.removeQueries({ queryKey: qk.me })
  const current = router.currentRoute.value
  if (current.meta.public) return
  void router.replace({ name: 'login', query: { redirect: current.fullPath, expired: '1' } })
})

app.mount('#app')
registerServiceWorker()
