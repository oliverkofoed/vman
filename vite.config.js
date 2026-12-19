import { defineConfig } from "vite";
export default defineConfig({
  build: { outDir: "static/dist" },
  server: { proxy: { "/v1": "http://127.0.0.1:4321" } },
});
