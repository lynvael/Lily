import { useEffect, useRef, useState, type ReactNode } from "react";
import { Check, Copy, X } from "lucide-react";
import { Clipboard } from "@wailsio/runtime";
import { cn } from "cn";
import { Button } from "../../components/ui/button";
import { languageFromClassName } from "./markdownStream";

const COPY_FEEDBACK_MS = 1600;

type CopyState = "idle" | "copied" | "failed";

async function writeClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall back to the Wails clipboard (webview permission differences).
    }
  }
  try {
    await Clipboard.SetText(text);
    return true;
  } catch {
    return false;
  }
}

export function CodeBlock({
  code,
  className,
  children,
}: {
  code: string;
  className?: string;
  children: ReactNode;
}) {
  const language = languageFromClassName(className) ?? "text";
  const [copyState, setCopyState] = useState<CopyState>("idle");
  const [scrollable, setScrollable] = useState(false);
  const preRef = useRef<HTMLPreElement>(null);
  const codeRef = useRef<HTMLElement>(null);
  const resetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const copyAttemptRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    const pre = preRef.current;
    const codeElement = codeRef.current;
    if (!pre || !codeElement) {
      return;
    }
    const measure = () => {
      setScrollable(pre.scrollHeight > pre.clientHeight + 1);
    };
    const observer = new ResizeObserver(measure);
    observer.observe(pre);
    observer.observe(codeElement);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (resetTimerRef.current !== null) {
        clearTimeout(resetTimerRef.current);
        resetTimerRef.current = null;
      }
    };
  }, []);

  const copy = (): void => {
    const attempt = ++copyAttemptRef.current;
    if (resetTimerRef.current !== null) {
      clearTimeout(resetTimerRef.current);
      resetTimerRef.current = null;
    }
    setCopyState("idle");
    void writeClipboard(code).then((ok) => {
      if (!mountedRef.current || attempt !== copyAttemptRef.current) {
        return;
      }
      setCopyState(ok ? "copied" : "failed");
      resetTimerRef.current = setTimeout(() => {
        resetTimerRef.current = null;
        if (mountedRef.current && attempt === copyAttemptRef.current) {
          setCopyState("idle");
        }
      }, COPY_FEEDBACK_MS);
    });
  };

  const copied = copyState === "copied";
  const failed = copyState === "failed";

  return (
    <div className="my-2 w-full min-w-0 overflow-hidden rounded-lg border border-border bg-background/60 first:mt-0 last:mb-0">
      <div className="flex items-center justify-between gap-2 border-b border-border bg-muted/60 px-3 py-1">
        <span className="font-mono text-[11px] tracking-wide text-muted-foreground select-none">
          {language}
        </span>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={copy}
          aria-label={failed ? "Copy failed, try again" : "Copy code"}
          title={failed ? "Copy failed" : "Copy code"}
          className={cn(
            "h-6 gap-1 px-2 text-[11px] text-muted-foreground transition-colors hover:text-foreground",
            failed && "text-destructive hover:text-destructive",
          )}
        >
          {copied ? (
            <Check className="size-3" aria-hidden />
          ) : failed ? (
            <X className="size-3" aria-hidden />
          ) : (
            <Copy className="size-3" aria-hidden />
          )}
          <span aria-hidden>{copied ? "Copied" : failed ? "Copy failed" : "Copy"}</span>
        </Button>
      </div>
      <span role="status" aria-live="polite" className="sr-only">
        {copied ? "Copied to clipboard" : failed ? "Copy failed" : ""}
      </span>
      <pre
        ref={preRef}
        tabIndex={scrollable ? 0 : undefined}
        aria-label={scrollable ? `${language} code block — scroll for more` : undefined}
        className="max-h-80 overflow-auto p-3 font-mono text-xs leading-relaxed break-normal whitespace-pre focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset focus-visible:outline-none"
      >
        <code
          ref={codeRef}
          className={cn("hljs block w-max min-w-full bg-transparent p-0 font-mono", className)}
        >
          {children}
        </code>
      </pre>
    </div>
  );
}
