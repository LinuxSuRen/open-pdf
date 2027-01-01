import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The production build is embedded into the Go binary (see web/embed.go).
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    license: { fileName: 'assets/licenses.md' },
  },
})
