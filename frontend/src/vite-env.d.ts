/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** `mock` — force the mock backend; `wails` — require bindings; otherwise — auto. */
  readonly VITE_BACKEND?: "mock" | "wails";
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
