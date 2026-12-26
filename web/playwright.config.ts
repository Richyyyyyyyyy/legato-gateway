import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  use: {
    viewport: { width: 1440, height: 960 },
    locale: 'zh-CN',
    timezoneId: 'Asia/Shanghai',
    reducedMotion: 'reduce',
  },
  workers: 2,
  reporter: 'list',
  webServer: ['admin', 'user'].map((name, i) => ({
    command: `pnpm exec vite preview ${name} --host 127.0.0.1 --strictPort --port ${4780 + i}`,
    url: 'http://127.0.0.1:' + (4780 + i),
    reuseExistingServer: false,
  })),
})
