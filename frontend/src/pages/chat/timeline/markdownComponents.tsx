import {
  Children,
  createContext,
  isValidElement,
  useContext,
  type ComponentProps,
  type MouseEvent,
  type ReactNode,
} from "react";
import { Image as ImageIcon } from "lucide-react";
import { cn } from "cn";
import type { ExtraProps } from "react-markdown";
import { isSafeHref, openExternal } from "../../../shared/lib/openExternal";
import { CodeBlock } from "./CodeBlock";

function reactNodeToText(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number" || typeof node === "bigint") {
    return String(node);
  }
  if (Array.isArray(node)) {
    return node.map(reactNodeToText).join("");
  }
  if (isValidElement<{ children?: ReactNode }>(node)) {
    return reactNodeToText(node.props.children);
  }
  return "";
}

export function MarkdownParagraph({ node: _node, className, ...props }: ComponentProps<"p"> & ExtraProps) {
  return <p className={cn("my-2 leading-relaxed first:mt-0 last:mb-0", className)} {...props} />;
}

export function MarkdownH1({ children, node: _node }: ComponentProps<"h1"> & ExtraProps) {
  return <p className="mt-3 mb-1.5 text-base font-semibold first:mt-0">{children}</p>;
}

export function MarkdownH2({ children, node: _node }: ComponentProps<"h2"> & ExtraProps) {
  return <p className="mt-3 mb-1.5 text-[0.95rem] font-semibold first:mt-0">{children}</p>;
}

export function MarkdownH3({ children, node: _node }: ComponentProps<"h3"> & ExtraProps) {
  return <p className="mt-2.5 mb-1 text-sm font-semibold first:mt-0">{children}</p>;
}

export function MarkdownH4({ children, node: _node }: ComponentProps<"h4"> & ExtraProps) {
  return <p className="mt-2 mb-1 text-sm font-medium first:mt-0">{children}</p>;
}

export function MarkdownH5({ children, node: _node }: ComponentProps<"h5"> & ExtraProps) {
  return <p className="mt-2 mb-1 text-xs font-semibold tracking-wide uppercase first:mt-0">{children}</p>;
}

export function MarkdownH6({ children, node: _node }: ComponentProps<"h6"> & ExtraProps) {
  return <p className="mt-2 mb-1 text-xs font-medium text-muted-foreground first:mt-0">{children}</p>;
}

export function MarkdownUnorderedList({
  node: _node,
  className,
  ...props
}: ComponentProps<"ul"> & ExtraProps) {
  return (
    <ul
      className={cn(
        "my-2 list-disc space-y-1 pl-5 marker:text-muted-foreground first:mt-0 last:mb-0",
        className,
      )}
      {...props}
    />
  );
}

export function MarkdownOrderedList({
  node: _node,
  className,
  ...props
}: ComponentProps<"ol"> & ExtraProps) {
  return (
    <ol
      className={cn(
        "my-2 list-decimal space-y-1 pl-5 marker:text-muted-foreground first:mt-0 last:mb-0",
        className,
      )}
      {...props}
    />
  );
}

const TaskItemLabelContext = createContext<string | null>(null);

export function MarkdownListItem({
  node: _node,
  className,
  children,
  ...props
}: ComponentProps<"li"> & ExtraProps) {
  const item = (
    <li
      className={cn("pl-0.5 [&>ol]:my-1 [&>ul]:my-1", className)}
      {...props}
    >
      {children}
    </li>
  );
  if (!className?.split(/\s+/).includes("task-list-item")) {
    return item;
  }
  const label = reactNodeToText(children).replace(/\s+/g, " ").trim();
  return (
    <TaskItemLabelContext.Provider value={label || null}>
      {item}
    </TaskItemLabelContext.Provider>
  );
}

export function MarkdownBlockquote({
  node: _node,
  className,
  ...props
}: ComponentProps<"blockquote"> & ExtraProps) {
  return (
    <blockquote
      className={cn(
        "my-2 border-l-2 border-border pl-3 text-muted-foreground italic first:mt-0 last:mb-0",
        className,
      )}
      {...props}
    />
  );
}

export function MarkdownHr({ node: _node, className, ...props }: ComponentProps<"hr"> & ExtraProps) {
  return <hr className={cn("my-3 border-border", className)} {...props} />;
}

export function MarkdownStrong({ node: _node, className, ...props }: ComponentProps<"strong"> & ExtraProps) {
  return <strong className={cn("font-semibold", className)} {...props} />;
}

export function MarkdownDel({ node: _node, className, ...props }: ComponentProps<"del"> & ExtraProps) {
  return (
    <del className={cn("text-muted-foreground line-through", className)} {...props} />
  );
}

export function MarkdownCode({ node: _node, className, ...props }: ComponentProps<"code"> & ExtraProps) {
  return (
    <code
      className={cn("rounded bg-background/70 px-1.5 py-0.5 font-mono text-[0.85em]", className)}
      {...props}
    />
  );
}

export function MarkdownPre({ node: _node, children }: ComponentProps<"pre"> & ExtraProps) {
  const codeElement = Children.toArray(children).find((child) => isValidElement(child));
  if (!codeElement) {
    return (
      <pre className="my-2 overflow-auto rounded-lg border border-border bg-background/60 p-3 font-mono text-xs">
        {children}
      </pre>
    );
  }
  const codeProps = codeElement.props as { className?: string; children?: ReactNode };
  const code = reactNodeToText(codeProps.children).replace(/\n$/, "");
  return (
    <CodeBlock code={code} className={codeProps.className}>
      {codeProps.children}
    </CodeBlock>
  );
}

export function MarkdownLink({
  node: _node,
  href,
  children,
  className,
  ...props
}: ComponentProps<"a"> & ExtraProps) {
  const safeHref = href !== undefined && isSafeHref(href) ? href.trim() : null;
  if (safeHref === null) {
    return <span className={className}>{children}</span>;
  }
  const handleClick = (event: MouseEvent<HTMLAnchorElement>): void => {
    event.preventDefault();
    openExternal(safeHref);
  };
  const handleAuxClick = (event: MouseEvent<HTMLAnchorElement>): void => {
    if (event.button === 1) {
      event.preventDefault();
      openExternal(safeHref);
    }
  };
  return (
    <a
      {...props}
      href={safeHref}
      onClick={handleClick}
      onAuxClick={handleAuxClick}
      rel="noopener noreferrer"
      title={props.title ?? safeHref}
      className={cn(
        "font-medium break-words text-primary underline underline-offset-2 transition-colors hover:text-primary/80",
        className,
      )}
    >
      {children}
    </a>
  );
}

export function MarkdownImage({ node: _node, src, alt }: ComponentProps<"img"> & ExtraProps) {
  const label = alt && alt.trim() !== "" ? alt.trim() : "image";
  const title = typeof src === "string" && src !== "" ? src : undefined;
  return (
    <span
      title={title}
      className="mx-0.5 inline-flex max-w-full items-center gap-1 rounded-md border border-border bg-background/60 px-1.5 py-0.5 align-baseline text-xs text-muted-foreground"
    >
      <ImageIcon className="size-3 shrink-0" aria-hidden />
      <span className="truncate">[image: {label}]</span>
    </span>
  );
}

export function MarkdownTable({ node: _node, className, ...props }: ComponentProps<"table"> & ExtraProps) {
  return (
    <div className="my-2 overflow-x-auto first:mt-0 last:mb-0">
      <table className={cn("w-full border-collapse text-left text-xs", className)} {...props} />
    </div>
  );
}

export function MarkdownTableHead({
  node: _node,
  className,
  ...props
}: ComponentProps<"thead"> & ExtraProps) {
  return <thead className={cn("bg-background/50", className)} {...props} />;
}

export function MarkdownTableHeaderCell({
  node: _node,
  className,
  ...props
}: ComponentProps<"th"> & ExtraProps) {
  return (
    <th
      className={cn("border border-border px-2 py-1 font-medium", className)}
      {...props}
    />
  );
}

export function MarkdownTableCell({ node: _node, className, ...props }: ComponentProps<"td"> & ExtraProps) {
  return <td className={cn("border border-border px-2 py-1 align-top", className)} {...props} />;
}

export function MarkdownInput({ node: _node, type, checked }: ComponentProps<"input"> & ExtraProps) {
  const taskLabel = useContext(TaskItemLabelContext);
  if (type !== "checkbox") {
    return null;
  }
  return (
    <input
      type="checkbox"
      checked={Boolean(checked)}
      readOnly
      disabled
      aria-label={taskLabel ?? "Task item"}
      className="mr-1.5 translate-y-px accent-primary"
    />
  );
}
