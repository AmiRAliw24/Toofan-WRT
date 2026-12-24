import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';

export default defineConfig({
  plugins: [preact()],
  build: {
    outDir: '../backend/web/dist',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    // Also the browsers of older phones, tablets and TVs.
    target: ['es2019', 'chrome80', 'safari14', 'firefox78', 'edge88'],
  },
  server: {
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
});
