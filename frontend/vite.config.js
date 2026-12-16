import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8080",
        configure(proxy) {
          proxy.on("proxyReq", (proxyReq) => {
            const token = process.env.API_TOKEN;
            if (token) {
              proxyReq.setHeader("Authorization", `Bearer ${token}`);
            }
          });
        },
      },
      "/health": "http://127.0.0.1:8080",
    },
  },
});
