/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** `mock` — принудительно мок-бэкенд; `wails` — требовать bindings; иначе — авто. */
  readonly VITE_BACKEND?: "mock" | "wails";
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
