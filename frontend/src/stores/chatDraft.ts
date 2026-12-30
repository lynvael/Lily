/** Restores failed text into the single draft only when no newer draft exists. */
export function restoreDraftText(current: string, failedText: string): string {
  if (failedText === "" || current !== "") {
    return current;
  }
  return failedText;
}
