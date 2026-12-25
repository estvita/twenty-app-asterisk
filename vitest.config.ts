import tsconfigPaths from 'vite-tsconfig-paths';
import { defineConfig } from 'vitest/config';

// Integration tests install the app and save calls. Use a test Twenty: see README.md, "Development".
const { TWENTY_API_URL = '', TWENTY_API_KEY = '', ASTERISK_SECRET = '' } = process.env;

export default defineConfig({
  plugins: [
    tsconfigPaths({
      projects: ['tsconfig.spec.json'],
      ignoreConfigErrors: true,
    }),
  ],
  test: {
    testTimeout: 60_000,
    hookTimeout: 120_000,
    fileParallelism: false,
    include: ['src/**/*.integration-test.ts'],
    globalSetup: ['src/__tests__/global-setup.ts'],
    env: { TWENTY_API_URL, TWENTY_API_KEY, ASTERISK_SECRET },
  },
});
