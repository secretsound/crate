/// <reference types="vite/client" />

declare const __CRATE_MOCK__: boolean

interface ImportMetaEnv {
  readonly VITE_MOCK?: string
}

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<object, object, unknown>
  export default component
}
