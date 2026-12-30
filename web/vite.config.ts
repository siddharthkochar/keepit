import { svelte } from '@sveltejs/vite-plugin-svelte';
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { defineConfig, type Plugin } from 'vite';

function serviceWorker(): Plugin {
  return {
    name: 'keepit-service-worker',
    apply: 'build',
    enforce: 'post',
    generateBundle(_, bundle) {
      const own = ['theme.js', 'manifest.webmanifest', ...readdirSync('public/icons').map((f) => `icons/${f}`)];
      const built = Object.keys(bundle).filter((f) => f.startsWith('assets/'));
      const hash = createHash('sha256');
      for (const f of own) hash.update(readFileSync(`public/${f}`));
      for (const f of Object.keys(bundle).sort()) {
        const out = bundle[f];
        hash.update(f).update(out.type === 'chunk' ? out.code : out.source);
      }
      const files = ['/', ...[...built, ...own].map((f) => `/${f}`)];
      const source = readFileSync('src/sw.js', 'utf8')
        .replace('__VERSION__', hash.digest('hex').slice(0, 12))
        .replace('__FILES__', JSON.stringify(files));
      this.emitFile({ type: 'asset', fileName: 'sw.js', source });
    },
  };
}

// `npm run dev` uses the mock server (npm run mock) or KEEPIT_URL for data.
const server = process.env.KEEPIT_URL ?? 'http://127.0.0.1:8787';

export default defineConfig({
  plugins: [svelte(), serviceWorker()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    modulePreload: { polyfill: false },
    rolldownOptions: { input: { main: 'index.html', clip: 'clip.html' } },
  },
  server: { proxy: { '/api': server, '/media': server, '/thumb': server, '/shared/': server } },
  test: { include: ['tests/unit/**/*.test.ts'] },
} as any);
