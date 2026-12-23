/// <reference types="vite/client" />

interface ImportMetaEnv {
  /**
   * `mock` — force the mock backend (also included in production builds with
   * this env); `wails` — require bindings; otherwise — Wails backend in
   * production, auto with the mock fallback in dev.
   */
  readonly VITE_BACKEND?: "mock" | "wails";
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
