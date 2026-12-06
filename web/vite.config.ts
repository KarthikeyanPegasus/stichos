import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    allowedHosts: [".localhost", ".karth.in"],
    proxy: {
      "/api": {
        target: "http://localhost:8080",
        changeOrigin: false,
      },
      "/health": {
        target: "http://localhost:8080",
        changeOrigin: false,
      },
    },
  },
});
