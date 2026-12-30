import type {
  Message,
  MessageActivity,
  MessageActivityEntry,
  MessageActivityRange,
  MessageToolCall,
} from "../../../shared/api/backend";
import {
  buildReplyActivityModel,
  type ActivityEntryStatus,
  type ReplyActivityEntryInput,
  type ReplyActivityModel,
  type ReplyActivityStatus,
} from "./activityModel.ts";

const KNOWN_KINDS = new Set(["reasoning", "commentary", "final", "action", "generic"]);
const KNOWN_TOOL_STATUSES = new Set(["running", "completed", "failed", "cancelled"]);

export interface MessageActivityView {
  model: ReplyActivityModel;
  displayText: string;
  activityVisible: boolean;
}

export interface Utf8Slice {
  valid: boolean;
  partial: boolean;
  text: string;
}

export function utf8ByteLength(text: string): number {
  let bytes = 0;
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index);
    if (code < 0x80) {
      bytes += 1;
    } else if (code < 0x800) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff && index + 1 < text.length) {
      const next = text.charCodeAt(index + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        bytes += 4;
        index += 1;
      } else {
        bytes += 3;
      }
    } else {
      bytes += 3;
    }
  }
  return bytes;
}

export function sliceUtf8Bytes(text: string, start: number, end: number): Utf8Slice {
  if (
    !Number.isInteger(start) ||
    !Number.isInteger(end) ||
    start < 0 ||
    end < start
  ) {
    return { valid: false, partial: false, text: "" };
  }
  if (start === 0 && end === 0) {
    return { valid: true, partial: false, text: "" };
  }
  let byteOffset = 0;
  let started = false;
  let startValid = false;
  let out = "";
  for (let index = 0; index < text.length; ) {
    const point = text.codePointAt(index) ?? 0;
    const charLength = point > 0xffff ? 2 : 1;
    const charBytes =
      point <= 0x7f ? 1 : point <= 0x7ff ? 2 : point <= 0xffff ? 3 : 4;
    const charStart = byteOffset;
    const charEnd = byteOffset + charBytes;
    if (charStart === start) {
      startValid = true;
    }
    if (charStart === end) {
      return { valid: startValid, partial: false, text: out };
    }
    if (charEnd > start && charStart < end) {
      if (!started) {
        if (charStart < start) {
          return { valid: false, partial: false, text: "" };
        }
        started = true;
      }
      out += text.slice(index, index + charLength);
    }
    byteOffset = charEnd;
    index += charLength;
  }
  if (byteOffset === start) {
    startValid = true;
  }
  if (byteOffset === end) {
    return { valid: startValid, partial: false, text: out };
  }
  if (end > byteOffset) {
    if (byteOffset < start) {
      return { valid: startValid, partial: startValid, text: "" };
    }
    if (!startValid && start !== 0 && byteOffset !== start) {
      return { valid: false, partial: false, text: "" };
    }
    return { valid: startValid, partial: startValid, text: out };
  }
  return { valid: false, partial: false, text: "" };
}

interface ProjectedText {
  status: "ok" | "partial" | "invalid";
  text: string;
}

function projectRange(
  message: Message,
  range: MessageActivityRange | undefined,
  expectedSource: "text" | "reasoning" | null,
): ProjectedText {
  if (
    range === undefined ||
    typeof range !== "object" ||
    range === null ||
    typeof range.source !== "string" ||
    typeof range.start !== "number" ||
    typeof range.end !== "number" ||
    (range.source !== "text" && range.source !== "reasoning")
  ) {
    return { status: "invalid", text: "" };
  }
  if (expectedSource !== null && range.source !== expectedSource) {
    return { status: "invalid", text: "" };
  }
  const sourceText = range.source === "text" ? message.content : message.reasoning;
  const slice = sliceUtf8Bytes(sourceText, range.start, range.end);
  if (!slice.valid) {
    return { status: "invalid", text: "" };
  }
  return { status: slice.partial ? "partial" : "ok", text: slice.text };
}

function normalizeToolStatus(status: unknown): ActivityEntryStatus | null {
  return typeof status === "string" && KNOWN_TOOL_STATUSES.has(status)
    ? (status as ActivityEntryStatus)
    : null;
}

function normalizeReplyStatus(status: Message["status"]): ReplyActivityStatus {
  switch (status) {
    case "pending":
    case "streaming":
    case "completed":
    case "failed":
    case "cancelled":
      return status;
    default:
      return "completed";
  }
}

function measuredDurationMs(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) && value >= 0
    ? value
    : undefined;
}

function nonEmpty(value: unknown): string | undefined {
  if (typeof value !== "string") {
    return undefined;
  }
  const trimmed = value.trim();
  return trimmed !== "" ? trimmed : undefined;
}

function roundStatus(
  boundary: string | undefined,
  live: boolean,
): ActivityEntryStatus | null {
  switch (boundary) {
    case "open":
      return live ? "running" : null;
    case "tool_calls":
    case "completed":
    case "failed":
    case "cancelled":
      return "completed";
    default:
      return null;
  }
}

function buildLegacyEntries(message: Message, live: boolean): ReplyActivityEntryInput[] {
  const entries: ReplyActivityEntryInput[] = [];
  if (message.reasoning !== "") {
    entries.push({
      id: "legacy:reasoning",
      kind: "reasoning",
      text: message.reasoning,
      status: live ? "running" : "completed",
    });
  }
  for (const call of message.toolCalls) {
    entries.push(actionEntryInput(call, undefined, undefined, undefined, undefined));
  }
  return entries;
}

function actionEntryInput(
  call: MessageToolCall | undefined,
  label: string | undefined,
  group: string | undefined,
  semanticKind: string | undefined,
  durationMs: number | undefined,
): ReplyActivityEntryInput {
  const entry: ReplyActivityEntryInput = {
    id: call?.id ?? "",
    kind: "action",
    ...(label !== undefined ? { label } : {}),
    ...(group !== undefined ? { group } : {}),
    ...(semanticKind !== undefined ? { semanticKind } : {}),
    ...(call !== undefined ? { name: call.name } : {}),
    ...(call?.arguments !== undefined && call.arguments !== ""
      ? { arguments: call.arguments }
      : {}),
    ...(call?.result !== undefined && call.result !== ""
      ? { result: call.result }
      : {}),
    ...(call !== undefined ? { status: normalizeToolStatus(call.status) ?? undefined } : {}),
    ...(call?.isError === true ? { isError: true } : {}),
    ...(call?.truncated === true ? { truncated: true } : {}),
    ...(durationMs !== undefined ? { durationMs } : {}),
  };
  return entry;
}

interface IndexedActivity {
  entries: ReplyActivityEntryInput[];
  finalProjections: ProjectedText[];
  provisionalProjections: ProjectedText[];
  hasUnknownKind: boolean;
  hasStructuredEntry: boolean;
  hasGenericEntry: boolean;
  hasInvalidTextRange: boolean;
  hasRounds: boolean;
  hasOpenRound: boolean;
}

function indexActivity(
  message: Message,
  activity: MessageActivity,
  live: boolean,
): IndexedActivity {
  const boundaries = new Map<number, string>();
  for (const round of activity.rounds) {
    if (
      round !== null &&
      typeof round === "object" &&
      Number.isInteger(round.number) &&
      round.number >= 1 &&
      typeof round.boundary === "string"
    ) {
      boundaries.set(round.number, round.boundary);
    }
  }
  const hasRounds = boundaries.size > 0;
  const openRounds = new Set<number>();
  for (const [number, boundary] of boundaries) {
    if (boundary === "open") {
      openRounds.add(number);
    }
  }
  const calls = new Map(message.toolCalls.map((call) => [call.id, call]));
  const seen = new Set<string>();
  const entries: ReplyActivityEntryInput[] = [];
  const finalProjections: ProjectedText[] = [];
  const provisionalProjections: ProjectedText[] = [];
  let hasUnknownKind = false;
  let hasStructuredEntry = false;
  let hasGenericEntry = false;
  let hasInvalidTextRange = false;

  for (const rawEntry of activity.entries as readonly (MessageActivityEntry | null)[]) {
    if (rawEntry === null || typeof rawEntry !== "object") {
      continue;
    }
    const id = typeof rawEntry.id === "string" ? rawEntry.id : "";
    if (id === "" || seen.has(id)) {
      continue;
    }
    seen.add(id);
    const rawKind = typeof rawEntry.kind === "string" ? rawEntry.kind : "";
    const knownKind = KNOWN_KINDS.has(rawKind);
    if (!knownKind) {
      hasUnknownKind = true;
    }
    const kind = knownKind ? rawKind : "generic";
    if (kind === "generic") {
      hasGenericEntry = true;
    } else {
      hasStructuredEntry = true;
    }
    const metadata =
      rawEntry.metadata !== null && typeof rawEntry.metadata === "object"
        ? rawEntry.metadata
        : undefined;
    const label = nonEmpty(metadata?.label);
    const group = nonEmpty(metadata?.group) ?? nonEmpty(metadata?.kind);
    const semanticKind = nonEmpty(metadata?.kind);
    const durationMs = measuredDurationMs(rawEntry.timing?.durationMs);

    if (kind === "action") {
      const call = calls.get(id);
      const input = actionEntryInput(call, label, group, semanticKind, durationMs);
      input.id = id;
      entries.push(input);
      continue;
    }

    let projection: ProjectedText = { status: "invalid", text: "" };
    if (kind === "reasoning") {
      projection = projectRange(message, rawEntry.range, "reasoning");
    } else if (kind === "commentary" || kind === "final") {
      projection = projectRange(message, rawEntry.range, "text");
    } else if (rawEntry.range !== undefined) {
      projection = projectRange(message, rawEntry.range, null);
    }
    if (
      (kind === "commentary" || kind === "final") &&
      projection.status === "invalid"
    ) {
      hasInvalidTextRange = true;
    }
    const boundary = hasRounds ? boundaries.get(rawEntry.round) : undefined;
    const status =
      kind === "generic" && rawEntry.range === undefined
        ? null
        : roundStatus(boundary, live);

    if (kind === "final") {
      finalProjections.push(projection);
      if (hasRounds && openRounds.has(rawEntry.round)) {
        provisionalProjections.push(projection);
      }
      continue;
    }
    const provisional =
      hasRounds &&
      openRounds.has(rawEntry.round) &&
      (kind === "commentary" || kind === "final");
    if (
      hasRounds &&
      openRounds.has(rawEntry.round) &&
      (kind === "commentary" || kind === "final")
    ) {
      provisionalProjections.push(projection);
    }
    if (live && provisional) {
      continue;
    }
    const text = projection.status !== "invalid" ? projection.text : undefined;
    entries.push({
      id,
      kind,
      ...(label !== undefined ? { label } : {}),
      ...(group !== undefined ? { group } : {}),
      ...(semanticKind !== undefined ? { semanticKind } : {}),
      ...(text !== undefined ? { text } : {}),
      ...(status !== null ? { status } : {}),
      ...(durationMs !== undefined ? { durationMs } : {}),
    });
  }

  return {
    entries,
    finalProjections,
    provisionalProjections,
    hasUnknownKind,
    hasStructuredEntry,
    hasGenericEntry,
    hasInvalidTextRange,
    hasRounds,
    hasOpenRound: openRounds.size > 0,
  };
}

function finalTextOr(
  content: string,
  finalProjections: readonly ProjectedText[],
): { usable: boolean; text: string } {
  if (finalProjections.length === 0) {
    return { usable: false, text: "" };
  }
  let text = "";
  let partial = false;
  for (const projection of finalProjections) {
    if (projection.status === "invalid") {
      return { usable: false, text: content };
    }
    if (projection.status === "partial") {
      partial = true;
    }
    text += projection.text;
  }
  if (partial) {
    return { usable: true, text };
  }
  if (text === "" && content !== "") {
    return { usable: false, text: content };
  }
  return { usable: true, text };
}

function resolveDisplayText(
  message: Message,
  activity: MessageActivity,
  indexed: IndexedActivity,
  live: boolean,
): string {
  const content = message.content;
  const trusted =
    activity.version === 1 &&
    !indexed.hasUnknownKind &&
    (indexed.hasStructuredEntry || !indexed.hasGenericEntry);
  if (!trusted) {
    return content;
  }
  if (!indexed.hasRounds) {
    return content;
  }
  if (live) {
    if (indexed.hasOpenRound) {
      let text = "";
      let sawInvalid = false;
      for (const projection of indexed.provisionalProjections) {
        if (projection.status === "invalid") {
          sawInvalid = true;
          continue;
        }
        text += projection.text;
      }
      if (indexed.provisionalProjections.length > 0) {
        return sawInvalid && text === "" && content !== "" ? content : text;
      }
      return "";
    }
    if (indexed.finalProjections.length > 0) {
      const final = finalTextOr(content, indexed.finalProjections);
      return final.usable ? final.text : content;
    }
    return "";
  }
  if (indexed.hasOpenRound) {
    // A terminal status with an open round means the closing activity update
    // has not arrived yet; keep the canonical text visible until it does.
    return content;
  }
  if (message.status === "completed") {
    if (indexed.finalProjections.length === 0) {
      return indexed.hasInvalidTextRange ? content : "";
    }
    const final = finalTextOr(content, indexed.finalProjections);
    return final.usable ? final.text : content;
  }
  return "";
}

export function buildMessageActivityView(message: Message): MessageActivityView {
  const live = message.status === "pending" || message.status === "streaming";
  let entries: ReplyActivityEntryInput[];
  let displayText: string;
  let currentOperation: string | undefined;

  if (message.role !== "assistant") {
    entries = [];
    displayText = message.content;
  } else if (message.activity !== undefined && message.activity !== null) {
    const indexed = indexActivity(message, message.activity, live);
    entries = indexed.entries;
    displayText = resolveDisplayText(message, message.activity, indexed, live);
    if (live && indexed.provisionalProjections.length > 0) {
      currentOperation = "Writing…";
    }
  } else {
    entries = buildLegacyEntries(message, live);
    displayText = message.content;
  }

  const model = buildReplyActivityModel({
    messageId: message.id,
    replyStatus: normalizeReplyStatus(message.status),
    entries,
    ...(currentOperation !== undefined ? { currentOperation } : {}),
  });
  return {
    model,
    displayText,
    activityVisible: model.visible,
  };
}
