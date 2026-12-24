import { defineConfig } from "vite";
export default defineConfig({
  root: "dashboard",
  build: { outDir: "../static/dist", emptyOutDir: true },
  server: {
    proxy: { "/v1": "http://127.0.0.1:4321" },
    fs: {
      deny: [
        ".env",
        ".env.*",
        "*.{crt,pem,key}",
        "**/.git/**",
        "**/{machines,certs,logins,.build}/**",
      ],
    },
  },
});
