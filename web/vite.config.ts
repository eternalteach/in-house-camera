import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  build: { outDir: "../server/internal/webui/dist", emptyOutDir: true, modulePreload: { polyfill: false } },
  test: { environment: "jsdom", globals: true },
});
