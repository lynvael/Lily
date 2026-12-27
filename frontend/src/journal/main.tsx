import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import JournalApp from "../features/journal/JournalApp";
import { JournalUnavailable } from "../features/journal/JournalUnavailable";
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
        <JournalApp />
      </StrictMode>,
    );
  })
  .catch((error: unknown) => {
    const message = error instanceof Error ? error.message : String(error);
    root.render(
      <JournalUnavailable error={message} onRetry={() => window.location.reload()} />,
    );
  });
