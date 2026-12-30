export interface PageData<T> {
  items: T[];
  olderCursor: string;
  newerCursor: string;
}

export interface WindowPage {
  keys: string[];
  olderCursor: string;
  newerCursor: string;
}

export interface PageWindow<T> {
  items: T[];
  pages: WindowPage[];
  olderCursor: string;
  newerCursor: string;
}

export const MAX_PAGE_WINDOW_PAGES = 4;

function dedupe<T>(items: readonly T[], keyOf: (item: T) => string): T[] {
  const seen = new Set<string>();
  const result: T[] = [];
  for (const item of items) {
    const key = keyOf(item);
    if (seen.has(key)) {
      continue;
    }
    seen.add(key);
    result.push(item);
  }
  return result;
}

function keysOf<T>(items: readonly T[], keyOf: (item: T) => string): string[] {
  return items.map(keyOf);
}

function trimPages<T>(
  items: T[],
  pages: WindowPage[],
  keyOf: (item: T) => string,
  maxPages: number,
  side: "front" | "back",
): WindowPage[] {
  const dropped: WindowPage[] = [];
  while (pages.length > maxPages) {
    dropped.push(side === "front" ? pages.shift()! : pages.pop()!);
  }
  if (dropped.length === 0) {
    return pages;
  }
  const remainingKeys = new Set<string>();
  for (const page of pages) {
    for (const key of page.keys) {
      remainingKeys.add(key);
    }
  }
  const droppedKeys = new Set<string>();
  for (const page of dropped) {
    for (const key of page.keys) {
      droppedKeys.add(key);
    }
  }
  for (let index = items.length - 1; index >= 0; index -= 1) {
    const key = keyOf(items[index]);
    if (droppedKeys.has(key) && !remainingKeys.has(key)) {
      items.splice(index, 1);
    }
  }
  return pages;
}

export function createEmptyWindow<T>(): PageWindow<T> {
  return { items: [], pages: [], olderCursor: "", newerCursor: "" };
}

export function createNewestWindow<T>(
  page: PageData<T>,
  keyOf: (item: T) => string,
  maxPages = MAX_PAGE_WINDOW_PAGES,
): PageWindow<T> {
  const items = dedupe(page.items, keyOf);
  const keys = keysOf(items, keyOf);
  const pages: WindowPage[] =
    keys.length > 0
      ? [{ keys, olderCursor: page.olderCursor, newerCursor: page.newerCursor }]
      : [];
  void maxPages;
  return {
    items,
    pages,
    olderCursor: page.olderCursor,
    newerCursor: page.newerCursor,
  };
}

export function appendOlderWindow<T>(
  window: PageWindow<T>,
  page: PageData<T>,
  keyOf: (item: T) => string,
  maxPages = MAX_PAGE_WINDOW_PAGES,
): PageWindow<T> {
  const pageItems = dedupe(page.items, keyOf);
  const existingKeys = new Set(window.items.map(keyOf));
  const fresh = pageItems.filter((item) => !existingKeys.has(keyOf(item)));
  const items = [...fresh, ...window.items];
  let pages = window.pages;
  if (pageItems.length > 0) {
    pages = [
      {
        keys: keysOf(pageItems, keyOf),
        olderCursor: page.olderCursor,
        newerCursor: page.newerCursor,
      },
      ...pages,
    ];
  } else if (pages.length > 0) {
    pages = [{ ...pages[0], olderCursor: page.olderCursor }, ...pages.slice(1)];
  }
  const trimmed = trimPages(items, pages, keyOf, maxPages, "back");
  const olderCursor = page.olderCursor;
  const newerCursor =
    pageItems.length > 0 && trimmed.length > 0
      ? trimmed[trimmed.length - 1].newerCursor
      : window.newerCursor;
  return { items, pages: trimmed, olderCursor, newerCursor };
}

export function appendNewerWindow<T>(
  window: PageWindow<T>,
  page: PageData<T>,
  keyOf: (item: T) => string,
  maxPages = MAX_PAGE_WINDOW_PAGES,
): PageWindow<T> {
  const pageItems = dedupe(page.items, keyOf);
  const existingKeys = new Set(window.items.map(keyOf));
  const fresh = pageItems.filter((item) => !existingKeys.has(keyOf(item)));
  const items = [...window.items, ...fresh];
  let pages = window.pages;
  if (pageItems.length > 0) {
    pages = [
      ...pages,
      {
        keys: keysOf(pageItems, keyOf),
        olderCursor: page.olderCursor,
        newerCursor: page.newerCursor,
      },
    ];
  } else if (pages.length > 0) {
    pages = [
      ...pages.slice(0, -1),
      { ...pages[pages.length - 1], newerCursor: page.newerCursor },
    ];
  }
  const trimmed = trimPages(items, pages, keyOf, maxPages, "front");
  const olderCursor =
    pageItems.length > 0 && trimmed.length > 0
      ? trimmed[0].olderCursor
      : window.olderCursor;
  const newerCursor = page.newerCursor;
  return { items, pages: trimmed, olderCursor, newerCursor };
}

export function updateWindowItems<T>(window: PageWindow<T>, items: T[]): PageWindow<T> {
  return window.items === items ? window : { ...window, items };
}
