import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { readFileSync } from 'node:fs'

export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'manrope-license',
      apply: 'build',
      generateBundle() {
        this.emitFile({
          type: 'asset',
          fileName: 'Manrope-LICENSE.txt',
          source: readFileSync(new URL(import.meta.resolve('@fontsource-variable/manrope/LICENSE'))),
        })
      },
    },
  ],
  build: { license: { fileName: 'THIRD-PARTY-LICENSES.md' } },
  server: { fs: { allow: [import.meta.dirname] } },
})
