import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    host: true,
    port: 5173,
    proxy: {
      '/agent.md': 'http://backend:8080',
      '/api': {
        target: 'http://backend:8080',
        changeOrigin: true,
      },
    },
  },
})
