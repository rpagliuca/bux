import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

// Em desenvolvimento, /api vai para o servidor Go (BUX_API, padrão 127.0.0.1:8799).
const api = process.env.BUX_API ?? "http://127.0.0.1:8799"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: { proxy: { "/api": api } },
})
