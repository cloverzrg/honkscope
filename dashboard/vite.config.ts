import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  base: '/dashboard/',
  plugins: [react(), tailwindcss()],
  build: { outDir: '../internal/dashboard/static/dist', emptyOutDir: true },
  server: { host: '127.0.0.1', proxy: { '/api/dashboard': 'http://127.0.0.1:3070' } },
})
