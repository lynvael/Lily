import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { ErrorNotice } from "../shared/ui/ErrorNotice";
import { initBackend } from "../shared/api/backend";
import "../shared/styles/globals.css";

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
        <div className="w-full max-w-md space-y-3">
          <h1 className="text-center text-lg font-semibold">Lily cannot start</h1>
          <ErrorNotice operation="startup" diagnostic={message} className="text-left" />
        </div>
      </main>,
    );
  });
