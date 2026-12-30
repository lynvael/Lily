/** Error text from an unknown exception (bound methods reject with RuntimeError). */
export function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  if (typeof error === "string" && error) {
    return error;
  }
  return "Unknown error";
}

// shadcn/ui components generated with aliases.utils = "@/shared/lib/utils" import cn from here.
export { cn } from "cn";
