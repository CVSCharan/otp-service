import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

const serverPort = process.env.SERVER_PORT || '3000'
const vitePort = Number(process.env.VITE_PORT || 5173)

export default defineConfig({
  plugins: [react()],
  base: '/admin/',
  server: {
    port: vitePort,
    proxy: {
      '/admin/api': {
        target: `http://localhost:${serverPort}`,
        changeOrigin: true,
      },
      '/api': {
        target: `http://localhost:${serverPort}`,
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
