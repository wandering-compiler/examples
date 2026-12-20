import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [],
  build: {
    // The gateway serves dist/ (embedded in its image when deployed, from
    // disk on the local stack); the manifest lets it cache the hashed files
    // for a year.
    outDir: 'dist',
    manifest: true,
  },
  server: {
    // `w17ctl stack up --dev web`: the dev server forwards the API to
    // the stack's gateway, so the page calls its own origin as it does when
    // deployed.
    proxy: {
      '/api': { target: process.env.W17_API_INTERNAL_URL ?? 'http://localhost:8080', ws: true },
    },
  },
});
