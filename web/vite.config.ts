import fs from "node:fs";
import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const VAD_ASSET_SOURCES = [
  { pkg: "@ricky0123/vad-web/dist", file: "vad.worklet.bundle.min.js", mime: "text/javascript; charset=utf-8" },
  { pkg: "@ricky0123/vad-web/dist", file: "silero_vad_v5.onnx", mime: "application/octet-stream" },
  { pkg: "onnxruntime-web/dist", file: "ort-wasm-simd-threaded.mjs", mime: "text/javascript; charset=utf-8" },
  { pkg: "onnxruntime-web/dist", file: "ort-wasm-simd-threaded.wasm", mime: "application/wasm" },
] as const;

function preserveGitkeepPlugin(): Plugin {
  return {
    name: "preserve-dist-gitkeep",
    closeBundle() {
      const distDir = path.resolve(__dirname, "dist");
      fs.mkdirSync(distDir, { recursive: true });
      fs.writeFileSync(path.join(distDir, ".gitkeep"), "");
    },
  };
}

function sileroVadAssetsPlugin(): Plugin {
  return {
    name: "silero-vad-assets",
    configureServer(server) {
      server.middlewares.use("/vad", (req, res, next) => {
        const rawPath = (req.url ?? "").split("?")[0] ?? "";
        const reqFile = rawPath.replace(/^\/+/, "");
        const asset = VAD_ASSET_SOURCES.find((entry) => entry.file === reqFile);
        if (!asset) {
          next();
          return;
        }
        const fullPath = path.resolve(__dirname, "node_modules", asset.pkg, asset.file);
        if (!fs.existsSync(fullPath)) {
          next();
          return;
        }
        res.setHeader("Content-Type", asset.mime);
        fs.createReadStream(fullPath).pipe(res);
      });
    },
    closeBundle() {
      const targetDir = path.resolve(__dirname, "dist", "vad");
      fs.mkdirSync(targetDir, { recursive: true });
      for (const asset of VAD_ASSET_SOURCES) {
        const src = path.resolve(__dirname, "node_modules", asset.pkg, asset.file);
        if (!fs.existsSync(src)) {
          throw new Error(`silero-vad-assets: missing ${src}`);
        }
        fs.copyFileSync(src, path.join(targetDir, asset.file));
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), sileroVadAssetsPlugin(), preserveGitkeepPlugin()],
  assetsInclude: ["**/*.onnx"],
  optimizeDeps: {
    exclude: ["onnxruntime-web"],
  },
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:17070",
        changeOrigin: true,
      },
    },
  },
});
