export const ACTIVITY_EXPANSION_STORAGE_KEY = "lily.chat.activityExpansion";

export interface ActivityExpansionStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

export interface MessageActivityExpansion {
  summary?: true;
  groups?: string[];
  details?: string[];
}

export type ActivityExpansionState = Record<string, MessageActivityExpansion>;

function sanitizeIdArray(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  const seen = new Set<string>();
  const result: string[] = [];
  for (const item of value) {
    if (typeof item !== "string" || item === "" || seen.has(item)) {
      continue;
    }
    seen.add(item);
    result.push(item);
  }
  return result;
}

function sanitizeMessageExpansion(value: unknown): MessageActivityExpansion | null {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return null;
  }
  const record = value as Record<string, unknown>;
  const result: MessageActivityExpansion = {};
  if (record.summary === true) {
    result.summary = true;
  }
  const groups = sanitizeIdArray(record.groups);
  if (groups.length > 0) {
    result.groups = groups;
  }
  const details = sanitizeIdArray(record.details);
  if (details.length > 0) {
    result.details = details;
  }
  return result.summary === true || groups.length > 0 || details.length > 0 ? result : null;
}

export function parseActivityExpansion(raw: string | null): ActivityExpansionState {
  if (typeof raw !== "string" || raw.trim() === "") {
    return {};
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      return {};
    }
    const result: ActivityExpansionState = {};
    for (const [messageId, value] of Object.entries(parsed as Record<string, unknown>)) {
      if (messageId === "") {
        continue;
      }
      const message = sanitizeMessageExpansion(value);
      if (message !== null) {
        result[messageId] = message;
      }
    }
    return result;
  } catch {
    return {};
  }
}

export function serializeActivityExpansion(state: ActivityExpansionState): string {
  const clean: ActivityExpansionState = {};
  for (const [messageId, value] of Object.entries(state)) {
    if (messageId === "") {
      continue;
    }
    const message = sanitizeMessageExpansion(value);
    if (message !== null) {
      clean[messageId] = message;
    }
  }
  return JSON.stringify(clean);
}

export function defaultActivityExpansionStorage(): ActivityExpansionStorage | null {
  try {
    if (typeof window === "undefined") {
      return null;
    }
    return window.localStorage;
  } catch {
    return null;
  }
}

export function readActivityExpansion(
  storage: ActivityExpansionStorage | null = defaultActivityExpansionStorage(),
): ActivityExpansionState {
  if (storage === null) {
    return {};
  }
  try {
    return parseActivityExpansion(storage.getItem(ACTIVITY_EXPANSION_STORAGE_KEY));
  } catch {
    return {};
  }
}

export function writeActivityExpansion(
  state: ActivityExpansionState,
  storage: ActivityExpansionStorage | null = defaultActivityExpansionStorage(),
): void {
  if (storage === null) {
    return;
  }
  try {
    storage.setItem(ACTIVITY_EXPANSION_STORAGE_KEY, serializeActivityExpansion(state));
  } catch {
    // Storage can be unavailable or full; expansion stays in-memory.
  }
}

export function isSummaryExpanded(
  state: ActivityExpansionState,
  messageId: string,
): boolean {
  return state[messageId]?.summary === true;
}

export function isGroupExpanded(
  state: ActivityExpansionState,
  messageId: string,
  groupId: string,
): boolean {
  return state[messageId]?.groups?.includes(groupId) === true;
}

export function isDetailExpanded(
  state: ActivityExpansionState,
  messageId: string,
  detailId: string,
): boolean {
  return state[messageId]?.details?.includes(detailId) === true;
}

function withMessageExpansion(
  state: ActivityExpansionState,
  messageId: string,
  expansion: MessageActivityExpansion | null,
): ActivityExpansionState {
  const next = { ...state };
  if (
    expansion === null ||
    (expansion.summary !== true &&
      (expansion.groups === undefined || expansion.groups.length === 0) &&
      (expansion.details === undefined || expansion.details.length === 0))
  ) {
    delete next[messageId];
    return next;
  }
  next[messageId] = expansion;
  return next;
}

function toggleId(list: string[] | undefined, id: string): string[] {
  const current = list ?? [];
  return current.includes(id) ? current.filter((item) => item !== id) : [...current, id];
}

export function toggleSummaryExpanded(
  state: ActivityExpansionState,
  messageId: string,
): ActivityExpansionState {
  if (messageId === "") {
    return state;
  }
  const next: MessageActivityExpansion = { ...state[messageId] };
  if (next.summary === true) {
    delete next.summary;
  } else {
    next.summary = true;
  }
  return withMessageExpansion(state, messageId, next);
}

export function toggleGroupExpanded(
  state: ActivityExpansionState,
  messageId: string,
  groupId: string,
): ActivityExpansionState {
  if (messageId === "" || groupId === "") {
    return state;
  }
  const groups = toggleId(state[messageId]?.groups, groupId);
  const next: MessageActivityExpansion = { ...state[messageId] };
  if (groups.length > 0) {
    next.groups = groups;
  } else {
    delete next.groups;
  }
  return withMessageExpansion(state, messageId, next);
}

export function toggleDetailExpanded(
  state: ActivityExpansionState,
  messageId: string,
  detailId: string,
): ActivityExpansionState {
  if (messageId === "" || detailId === "") {
    return state;
  }
  const details = toggleId(state[messageId]?.details, detailId);
  const next: MessageActivityExpansion = { ...state[messageId] };
  if (details.length > 0) {
    next.details = details;
  } else {
    delete next.details;
  }
  return withMessageExpansion(state, messageId, next);
}

export function replaceMessageExpansion(
  state: ActivityExpansionState,
  messageId: string,
  expansion: MessageActivityExpansion | undefined,
): ActivityExpansionState {
  if (messageId === "") {
    return state;
  }
  return withMessageExpansion(state, messageId, expansion ?? null);
}
