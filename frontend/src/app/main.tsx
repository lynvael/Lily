import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { initBackend } from "../lib/backend";
import "../styles/globals.css";

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element #root not found");
}

const root = createRoot(rootElement);

void initBackend()
  .then(() => {
    root.render(
      <StrictMode>
        <App />
      </StrictMode>,
    );
  })
  .catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    root.render(
      <main className="flex min-h-screen items-center justify-center p-6">
        <div className="max-w-md space-y-2 text-center">
          <h1 className="text-lg font-semibold">Lily cannot start</h1>
          <p className="text-sm text-muted-foreground">{message}</p>
        </div>
      </main>,
    );
  });
