import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    // Dev proxy: the Go backend serves the API on :8080, so the Vite dev
    // server can stay same-origin — no VITE_API_URL / CORS juggling needed.
    proxy: {
      '/api': 'http://localhost:8080',
    },
  },
})
