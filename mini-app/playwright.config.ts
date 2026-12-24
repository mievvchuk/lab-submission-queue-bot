import { defineConfig, devices } from '@playwright/test';

// Перевіряємо зібраний застосунок зі справжнім Go-сервером і PostgreSQL. Telegram замінено підписаним тестовим входом.
export default defineConfig({
  testDir: 'e2e',
  workers: 1,
  retries: 0,
  reporter: 'list',
  use: { baseURL: 'http://localhost:9917', ...devices['Pixel 7'], locale: 'uk-UA', timezoneId: 'Europe/Kyiv' },
  webServer: { command: 'bash e2e/server.sh', url: 'http://localhost:9917/api/health/ready', timeout: 120_000, reuseExistingServer: false },
});
