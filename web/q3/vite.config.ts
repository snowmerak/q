import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { writeFileSync } from "node:fs";
import { join } from "node:path";

export default defineConfig({
  plugins: [
    react(),
    {
      name: "keep-embed-target",
      closeBundle() {
        writeFileSync(join(__dirname, "dist", ".gitkeep"), "");
      },
    },
  ],
  publicDir: false,
});
