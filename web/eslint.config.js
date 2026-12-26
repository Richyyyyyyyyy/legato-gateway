import js from '@eslint/js'
import vue from 'eslint-plugin-vue'
import ts from 'typescript-eslint'
import globals from 'globals'

export default ts.config(
  {
    ignores: [
      '.cache/**',
      '**/dist/**',
      'node_modules/**',
      'playwright-report/**',
      'test-results/**',
      'shared/sdk/control.d.ts',
    ],
  },
  js.configs.recommended,
  ...ts.configs.recommended,
  ...vue.configs['flat/essential'],
  {
    files: ['**/*.vue'],
    languageOptions: { globals: globals.browser, parserOptions: { parser: ts.parser } },
  },
  { rules: { 'vue/multi-word-component-names': 'off', 'vue/no-v-html': 'error' } },
)
