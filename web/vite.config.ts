import solid from "@solidjs/vite-plugin";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [solid()],
  // Go embeds this folder. public/.gitkeep is copied in so Git keeps it too.
  build: { outDir: "../internal/web/dist", emptyOutDir: true },
  server: { proxy: { "/api": process.env.API ?? "http://localhost:8080" } },
});
