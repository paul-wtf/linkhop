import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [
    sveltekit({
      preprocess: vitePreprocess(),
      adapter: adapter({
        pages: 'build',
        assets: 'build',
        fallback: 'index.html',
        precompress: false,
        strict: true
      }),
      prerender: {
        handleHttpError: ({ path, message }) => {
          if (path.startsWith('/api/')) return;
          throw new Error(message);
        }
      }
    })
  ],
  // Svelte 5 exportiert getrennte client/server-Builds; ohne "browser"-Condition
  // lädt Vitest den Server-Build und mount() schlägt fehl.
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  server: {
    port: 5173,
    // Vites Dev-Server blockt Requests mit 403, wenn der Query-String "://" enthält (seit Vite 5.4.x, CVE-2025-30208) —
    // genau das, was wir mit ?url=https://…
    // ständig tun. Nur Dev-Server-Check; adapter-static/Nginx ist nicht
    // betroffen.
    fs: { strict: false },
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/go': 'http://127.0.0.1:8080'
    }
  },
  test: {
    globals: true,
    environment: 'jsdom',
    environmentOptions: {
      jsdom: { url: 'http://localhost/' }
    },
    setupFiles: ['src/test/setup.ts'],
    include: ['src/**/*.{test,spec}.ts']
  }
});
