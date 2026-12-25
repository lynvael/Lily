import { existsSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";
import { defineConfig, type Plugin } from "vite";

// The wails plugin requires generated bindings (frontend/bindings) and fails the
// build without them; enable it only after `wails3 generate bindings` / in `wails3 dev`.
const bindingsDir = fileURLToPath(new URL("./bindings", import.meta.url));

// Vite clears dist before building, and //go:embed all:frontend/dist (in the root
// assets.go) does not compile without files in the directory. Recreate .gitkeep
// after every build so a fresh clone builds before the first frontend build.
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
    port: Number(process.env.WAILS_VITE_PORT) || 5173,
    strictPort: true,
  },
  build: {
    rollupOptions: {
      input: {
        main: fileURLToPath(new URL("./index.html", import.meta.url)),
        journal: fileURLToPath(new URL("./journal.html", import.meta.url)),
      },
    },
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
