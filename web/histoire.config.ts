import { defineConfig } from 'histoire'
import { HstVue } from '@histoire/plugin-vue'

export default defineConfig({
  plugins: [HstVue()],
  setupFile: './src/histoire.setup.ts',
  storyMatch: ['src/**/*.story.vue'],
  outDir: '.histoire/dist',
  theme: {
    title: 'Crate UI',
    darkClass: 'dark',
  },
  tree: {
    groups: [
      { id: 'brand', title: 'Brand' },
      { id: 'ui', title: 'Primitives' },
      { id: 'documents', title: 'Documents' },
    ],
  },
})
