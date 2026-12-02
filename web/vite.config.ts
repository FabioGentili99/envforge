import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// `npm run build` writes into the Go package that embeds the app (ADR-0044).
// `npm run dev` serves the app with hot reload and forwards /api to a running `envforge ui`.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "../internal/ui/dist",
    emptyOutDir: true,
    chunkSizeWarningLimit: 600,
  },
  server: {
    proxy: { "/api": "http://127.0.0.1:4173" },
  },
});
