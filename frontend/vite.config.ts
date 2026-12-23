import { existsSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";
import { defineConfig, type Plugin } from "vite";

// Плагин wails требует сгенерированные bindings (frontend/bindings) и роняет
// сборку без них; подключаем только после `wails3 generate bindings` / в `wails3 dev`.
const bindingsDir = fileURLToPath(new URL("./bindings", import.meta.url));

// Vite очищает dist перед сборкой, а //go:embed all:frontend/dist (в корневом
// assets.go) не компилируется без файлов в каталоге. .gitkeep пересоздаём после
// каждой сборки, чтобы свежий клон собирался до запуска фронтенд-сборки.
function keepGitkeep(): Plugin {
  const gitkeepPath = fileURLToPath(new URL("./dist/.gitkeep", import.meta.url));
  return {
    name: "lily:keep-gitkeep",
    closeBundle() {
      writeFileSync(gitkeepPath, "");
    },
  };
}

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  plugins: [
    react(),
    tailwindcss(),
    ...(existsSync(bindingsDir) ? [wails("./bindings")] : []),
    keepGitkeep(),
  ],
});
