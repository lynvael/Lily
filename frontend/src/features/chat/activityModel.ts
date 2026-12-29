import { formatDurationMs } from "./statsFormat.ts";

// Wire-independent view model for one assistant reply's activity. The future
// adapter maps canonical message data and the activity index into this input.
export type ReplyActivityStatus =
  | "pending"
  | "streaming"
  | "completed"
  | "failed"
  | "cancelled";

export type ActivityEntryKind =
  | "reasoning"
  | "commentary"
  | "final"
  | "action"
  | "generic";

export type ActivityEntryStatus = "running" | "completed" | "failed" | "cancelled";

export interface ReplyActivityEntryInput {
  id: string;
  kind: string;
  label?: string;
  group?: string;
  semanticKind?: string;
  status?: ActivityEntryStatus;
  text?: string;
  name?: string;
  arguments?: string;
  result?: string;
  error?: string;
  isError?: boolean;
  truncated?: boolean;
  durationMs?: number | null;
}

export interface ReplyActivityInput {
  messageId: string;
  replyStatus: ReplyActivityStatus;
  entries: ReplyActivityEntryInput[];
  currentOperation?: string | null;
}

export type ActivitySummaryTone = "muted" | "value" | "error" | "mono";

export interface ActivitySummaryRun {
  text: string;
  tone: ActivitySummaryTone;
}

export interface ActivitySummaryItem {
  key: string;
  text: string;
  runs: ActivitySummaryRun[];
}

export interface ReplyActivityMember {
  id: string;
  kind: ActivityEntryKind;
  label: string;
  toolName: string | null;
  group: string | null;
  semanticKind: string | null;
  monospace: boolean;
  status: ActivityEntryStatus | null;
  statusLabel: string | null;
  durationMs: number | null;
  durationText: string | null;
  preview: string | null;
  text: string | null;
  arguments: string | null;
  result: string | null;
  error: string | null;
  hasError: boolean;
  truncated: boolean;
}

export interface ReplyActivityRow {
  id: string;
  kind: ActivityEntryKind;
  label: string;
  monospace: boolean;
  count: number;
  grouped: boolean;
  status: ActivityEntryStatus | null;
  statusLabel: string | null;
  durationText: string | null;
  preview: string | null;
  members: ReplyActivityMember[];
}

export interface ReplyActivityCounts {
  reasoning: number;
  commentary: number;
  actions: number;
  generic: number;
  running: number;
  completed: number;
  failed: number;
  cancelled: number;
  errors: number;
}

export interface ReplyActivityModel {
  messageId: string;
  visible: boolean;
  live: boolean;
  summary: ActivitySummaryItem[];
  summaryText: string;
  counts: ReplyActivityCounts;
  rows: ReplyActivityRow[];
}

const STATUS_LABELS: Record<ActivityEntryStatus, string> = {
  running: "Running",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};

const KNOWN_KINDS = new Set<ActivityEntryKind>([
  "reasoning",
  "commentary",
  "final",
  "action",
  "generic",
]);

const KNOWN_STATUSES = new Set<ActivityEntryStatus>([
  "running",
  "completed",
  "failed",
  "cancelled",
]);

interface ActiveEntry {
  kind: ActivityEntryKind;
  member: ReplyActivityMember;
}

function normalizeKind(kind: unknown): ActivityEntryKind {
  return typeof kind === "string" && KNOWN_KINDS.has(kind as ActivityEntryKind)
    ? (kind as ActivityEntryKind)
    : "generic";
}

function normalizeStatus(status: unknown): ActivityEntryStatus | null {
  return typeof status === "string" && KNOWN_STATUSES.has(status as ActivityEntryStatus)
    ? (status as ActivityEntryStatus)
    : null;
}

function measuredDurationMs(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null;
}

function collapseWhitespace(text: string): string {
  return text.replace(/\s+/g, " ").trim();
}

function actionToolName(entry: ReplyActivityEntryInput): string | null {
  const name = typeof entry.name === "string" ? entry.name.trim() : "";
  return name !== "" ? name : null;
}

function actionLabel(entry: ReplyActivityEntryInput): string {
  const name = actionToolName(entry);
  if (name !== null) {
    return name;
  }
  const label = typeof entry.label === "string" ? entry.label.trim() : "";
  return label !== "" ? label : "tool";
}

function textLabel(kind: ActivityEntryKind, entry: ReplyActivityEntryInput): string {
  if (kind === "reasoning") {
    return "Thought";
  }
  if (kind === "commentary") {
    return "Commentary";
  }
  const label = typeof entry.label === "string" ? entry.label.trim() : "";
  return label !== "" ? label : "Activity";
}

function buildMember(entry: ReplyActivityEntryInput, kind: ActivityEntryKind): ReplyActivityMember {
  const status = normalizeStatus(entry.status);
  const durationMs = measuredDurationMs(entry.durationMs);
  const text = typeof entry.text === "string" && entry.text !== "" ? entry.text : null;
  const preview =
    text !== null && (kind === "commentary" || kind === "generic")
      ? collapseWhitespace(text) || null
      : null;
  const args = typeof entry.arguments === "string" && entry.arguments !== "" ? entry.arguments : null;
  const result = typeof entry.result === "string" && entry.result !== "" ? entry.result : null;
  const error = typeof entry.error === "string" && entry.error !== "" ? entry.error : null;
  const hasError = status === "failed" || entry.isError === true;
  const toolName = kind === "action" ? actionToolName(entry) : null;
  const label = kind === "action" ? actionLabel(entry) : textLabel(kind, entry);
  const group = typeof entry.group === "string" ? entry.group.trim() : "";
  const semanticKind = typeof entry.semanticKind === "string" ? entry.semanticKind.trim() : "";

  return {
    id: entry.id,
    kind,
    label,
    toolName,
    group: group !== "" ? group : null,
    semanticKind: semanticKind !== "" ? semanticKind : null,
    monospace: kind === "action",
    status,
    statusLabel: status !== null ? STATUS_LABELS[status] : null,
    durationMs,
    durationText: durationMs !== null ? formatDurationMs(durationMs) : null,
    preview,
    text,
    arguments: args,
    result,
    error,
    hasError,
    truncated: entry.truncated === true,
  };
}

function groupShapeKey(member: ReplyActivityMember): string {
  return [
    member.toolName ?? member.label,
    member.group ?? "",
    member.semanticKind ?? "",
    member.status ?? "",
    member.hasError ? "error" : "ok",
    member.truncated ? "truncated" : "plain",
  ].join("\u0000");
}

function countItem(
  key: string,
  value: number,
  singular: string,
  plural = singular,
): ActivitySummaryItem {
  const label = value === 1 ? singular : plural;
  return {
    key,
    text: `${value} ${label}`,
    runs: [
      { text: String(value), tone: "value" },
      { text: ` ${label}`, tone: "muted" },
    ],
  };
}

function currentOperationItem(
  input: ReplyActivityInput,
  active: ActiveEntry[],
): ActivitySummaryItem | null {
  const live = input.replyStatus === "pending" || input.replyStatus === "streaming";
  if (!live) {
    return null;
  }
  const override = typeof input.currentOperation === "string" ? input.currentOperation.trim() : "";
  if (override !== "") {
    return {
      key: "current",
      text: override,
      runs: [{ text: override, tone: "muted" }],
    };
  }
  for (let index = active.length - 1; index >= 0; index--) {
    const { kind, member } = active[index];
    if (member.status !== "running") {
      continue;
    }
    if (kind === "action") {
      return {
        key: "current",
        text: `Running ${member.label}`,
        runs: [
          { text: "Running ", tone: "muted" },
          { text: member.label, tone: "mono" },
        ],
      };
    }
    if (kind === "reasoning") {
      return {
        key: "current",
        text: "Thinking…",
        runs: [{ text: "Thinking…", tone: "muted" }],
      };
    }
    if (kind === "commentary") {
      return {
        key: "current",
        text: "Writing…",
        runs: [{ text: "Writing…", tone: "muted" }],
      };
    }
    return {
      key: "current",
      text: "Working…",
      runs: [{ text: "Working…", tone: "muted" }],
    };
  }
  return null;
}

function buildRows(active: ActiveEntry[]): ReplyActivityRow[] {
  interface RowDraft {
    kind: ActivityEntryKind;
    label: string;
    monospace: boolean;
    preview: string | null;
    members: ReplyActivityMember[];
    shape: string | null;
  }

  const drafts: RowDraft[] = [];
  for (const { kind, member } of active) {
    if (kind === "action") {
      const shape = groupShapeKey(member);
      const last = drafts.length > 0 ? drafts[drafts.length - 1] : undefined;
      if (last !== undefined && last.kind === "action" && last.shape === shape) {
        last.members.push(member);
        continue;
      }
      drafts.push({
        kind,
        label: member.label,
        monospace: true,
        preview: null,
        members: [member],
        shape,
      });
    } else {
      drafts.push({
        kind,
        label: member.label,
        monospace: member.monospace,
        preview: member.preview,
        members: [member],
        shape: null,
      });
    }
  }

  return drafts.map((draft) => {
    const first = draft.members[0];
    const grouped = draft.members.length > 1;
    let durationText: string | null = null;
    if (!grouped) {
      durationText = first.durationText;
    } else if (draft.members.every((member) => member.durationMs !== null)) {
      const total = draft.members.reduce((sum, member) => sum + (member.durationMs ?? 0), 0);
      durationText = formatDurationMs(total);
    }
    return {
      id: grouped ? `group:${first.id}` : `entry:${first.id}`,
      kind: draft.kind,
      label: draft.label,
      monospace: draft.monospace,
      count: draft.members.length,
      grouped,
      status: first.status,
      statusLabel: first.statusLabel,
      durationText,
      preview: draft.preview,
      members: draft.members,
    };
  });
}

export function buildReplyActivityModel(input: ReplyActivityInput): ReplyActivityModel {
  const active: ActiveEntry[] = [];
  const seenIds = new Set<string>();
  for (const entry of input.entries) {
    if (entry === null || typeof entry !== "object") {
      continue;
    }
    const id = typeof entry.id === "string" ? entry.id : "";
    if (id.trim() === "" || seenIds.has(id)) {
      continue;
    }
    const kind = normalizeKind(entry.kind);
    if (kind === "final") {
      continue;
    }
    seenIds.add(id);
    active.push({ kind, member: buildMember(entry, kind) });
  }

  const counts: ReplyActivityCounts = {
    reasoning: 0,
    commentary: 0,
    actions: 0,
    generic: 0,
    running: 0,
    completed: 0,
    failed: 0,
    cancelled: 0,
    errors: 0,
  };
  let reasoningDurationMs = 0;
  let hasMeasuredReasoningDuration = false;
  let hasRunningReasoning = false;
  let createdConversations = 0;
  let genericCalls = 0;

  for (const { kind, member } of active) {
    switch (kind) {
      case "reasoning":
        counts.reasoning++;
        if (member.status === "running") {
          hasRunningReasoning = true;
        }
        break;
      case "commentary":
        counts.commentary++;
        break;
      case "action": {
        counts.actions++;
        const conversationAction =
          member.semanticKind === "conversation" || member.group === "conversation";
        if (conversationAction) {
          if (member.status === "completed" && !member.hasError) {
            createdConversations++;
          }
        } else {
          genericCalls++;
        }
        break;
      }
      default:
        counts.generic++;
        break;
    }
    if (member.status !== null) {
      counts[member.status]++;
    }
    if (member.hasError) {
      counts.errors++;
    }
    if (kind === "reasoning" && member.durationMs !== null) {
      reasoningDurationMs += member.durationMs;
      hasMeasuredReasoningDuration = true;
    }
  }

  const summary: ActivitySummaryItem[] = [];
  const current = active.length > 0 ? currentOperationItem(input, active) : null;
  if (current !== null) {
    summary.push(current);
  }
  if (counts.reasoning > 0 && !hasRunningReasoning) {
    const text = hasMeasuredReasoningDuration
      ? `Thought for ${formatDurationMs(reasoningDurationMs)}`
      : "Thought";
    summary.push({
      key: "reasoning",
      text,
      runs: [{ text, tone: "muted" }],
    });
  }
  if (createdConversations > 0) {
    const label = createdConversations === 1 ? "conversation" : "conversations";
    summary.push({
      key: "conversations-created",
      text: `Created ${createdConversations} ${label}`,
      runs: [
        { text: "Created ", tone: "muted" },
        { text: String(createdConversations), tone: "value" },
        { text: ` ${label}`, tone: "muted" },
      ],
    });
  }
  if (genericCalls > 0) {
    summary.push(countItem("calls", genericCalls, "call", "calls"));
  }
  if (counts.generic > 0) {
    summary.push(countItem("generic", counts.generic, "activity", "activities"));
  }
  if (counts.errors > 0) {
    const label = counts.errors === 1 ? "error" : "errors";
    summary.push({
      key: "errors",
      text: `${counts.errors} ${label}`,
      runs: [
        { text: String(counts.errors), tone: "error" },
        { text: ` ${label}`, tone: "muted" },
      ],
    });
  }
  if (summary.length === 0 && active.length > 0) {
    summary.push({
      key: "activity",
      text: "Activity",
      runs: [{ text: "Activity", tone: "muted" }],
    });
  }

  return {
    messageId: input.messageId,
    visible: active.length > 0,
    live: input.replyStatus === "pending" || input.replyStatus === "streaming",
    summary,
    summaryText: summary.map((item) => item.text).join(" · "),
    counts,
    rows: buildRows(active),
  };
}
