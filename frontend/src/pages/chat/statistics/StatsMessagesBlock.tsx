import { useId, useMemo, useState, type ReactNode } from "react";
import { ChevronDown, Loader2, MessageSquare } from "lucide-react";
import { cn } from "cn";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { Button } from "../../../shared/ui/button";
import type {
  DecisionCall,
  DecisionDetail,
  MessageKindUsage,
  MessageStats as MessageStatsData,
  UsageMessage,
} from "../../../shared/api/backend";
import { useProfilesStore } from "../../../entities/profile";
import { MessageStatsDetail } from "../MessageStats";
import { collectSoundTags, hideSoundTags } from "../soundTags";
import { Footnote, KindGlyph, SectionCard, StatRow } from "./StatsCommon";
import {
  UNKNOWN,
  countWithOutcomes,
  formatCostSummary,
  formatDecisionCallMeta,
  formatDurationMs,
  formatMessageDateTime,
  formatModelRef,
  formatPercentPrecise,
  formatPrettyJson,
  formatTokens,
  formatUnpricedNote,
} from "../statsFormat";
import { TONE_TEXT, kindTone } from "./statsTheme";

interface ProfileScope {
  kind: string;
  profileId: string;
  model: string;
}

interface SectionModel {
  key: string;
  kind: string;
  label: string;
  group: MessageKindUsage | null;
  reply: MessageStatsData | null;
}

function matchesScope(group: MessageKindUsage, scope: ProfileScope): boolean {
  return (
    group.kind === scope.kind &&
    group.profileId === scope.profileId &&
    group.model === scope.model
  );
}

function buildSections(message: UsageMessage, scope: ProfileScope | null): SectionModel[] {
  const groups = scope
    ? message.groups.filter((group) => matchesScope(group, scope))
    : message.groups;
  const reply = message.reply ?? null;
  const replyMatches =
    reply != null &&
    (scope == null ||
      (scope.kind === "llm" &&
        reply.profileId === scope.profileId &&
        reply.model === scope.model));
  const sections: SectionModel[] = [];
  let replyAttached = false;
  for (const group of groups) {
    const hostsReply =
      replyMatches &&
      reply != null &&
      !replyAttached &&
      group.kind === "llm" &&
      reply.profileId === group.profileId &&
      reply.model === group.model;
    if (hostsReply) {
      replyAttached = true;
    }
    sections.push({
      key: `${group.kind}:${group.profileId}:${group.model}`,
      kind: group.kind,
      label: formatModelRef(group.kind, group.profileId, group.model),
      group,
      reply: hostsReply ? reply : null,
    });
  }
  if (replyMatches && reply != null && !replyAttached) {
    sections.push({
      key: `reply:${reply.profileId}:${reply.model}`,
      kind: "llm",
      label: formatModelRef("llm", reply.profileId, reply.model),
      group: null,
      reply,
    });
  }
  return sections;
}

function buildMessageRows(messages: UsageMessage[], scope: ProfileScope | null) {
  const rows: { message: UsageMessage; sections: SectionModel[] }[] = [];
  for (const message of messages) {
    const sections = buildSections(message, scope);
    if (sections.length > 0) {
      rows.push({ message, sections });
    }
  }
  return rows;
}

function messageDisplayText(message: UsageMessage, soundTags: string[]): string {
  if (message.role !== "assistant" || message.text === "") {
    return message.text;
  }
  const filtered = hideSoundTags(message.text, { tags: soundTags, streaming: false });
  if (filtered.trim() === "" && message.text.trim() !== "") {
    return message.text;
  }
  return filtered;
}

function StatAccordion({
  open,
  onToggle,
  headerLeft,
  headerRight,
  regionLabel,
  children,
}: {
  open: boolean;
  onToggle: () => void;
  headerLeft: ReactNode;
  headerRight: ReactNode;
  regionLabel: string;
  children: ReactNode;
}) {
  const bodyId = useId();
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <h4 className="min-w-0">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={open ? bodyId : undefined}
          onClick={onToggle}
          className="flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-accent/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <ChevronDown
            className={cn(
              "size-3.5 shrink-0 text-muted-foreground transition-transform",
              open && "rotate-180",
            )}
            aria-hidden
          />
          {headerLeft}
          {headerRight}
        </button>
      </h4>
      {open && (
        <div
          id={bodyId}
          role="region"
          aria-label={regionLabel}
          className="flex min-w-0 flex-col gap-2 rounded-lg border bg-background/60 p-2.5"
        >
          {children}
        </div>
      )}
    </div>
  );
}

function CostFootnote({ group }: { group: MessageKindUsage }) {
  const unpriced = formatUnpricedNote(group.cost.unpricedCalls);
  return unpriced !== "" ? <Footnote>{unpriced}</Footnote> : null;
}

function LlmCompact({ group }: { group: MessageKindUsage }) {
  const tokensValue = group.tokensKnown
    ? `${formatTokens(group.tokens.total)} (in ${formatTokens(group.tokens.prompt)} · out ${formatTokens(group.tokens.completion)})`
    : UNKNOWN;
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <StatRow
        label="Calls"
        value={countWithOutcomes(group.calls, group.failedCalls, group.cancelledCalls)}
      />
      <StatRow label="Tokens" value={tokensValue} />
      {group.avgTtftMs != null && (
        <StatRow label="Avg TTFT" value={formatDurationMs(group.avgTtftMs)} />
      )}
      <StatRow label="Time" value={formatDurationMs(group.timeMs)} />
      <StatRow label="Estimated cost" value={formatCostSummary(group.cost)} />
      <CostFootnote group={group} />
      <Footnote>Reply detail not recorded.</Footnote>
    </div>
  );
}

function SttRows({ group }: { group: MessageKindUsage }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <StatRow
        label="Requests"
        value={countWithOutcomes(group.calls, group.failedCalls, group.cancelledCalls)}
      />
      <StatRow label="Audio input" value={formatDurationMs(group.audioInMs)} />
      <StatRow label="Time" value={formatDurationMs(group.timeMs)} />
      <StatRow label="Estimated cost" value={formatCostSummary(group.cost)} />
      <CostFootnote group={group} />
    </div>
  );
}

function TtsRows({ group }: { group: MessageKindUsage }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <StatRow
        label="Phrases"
        value={countWithOutcomes(group.calls, group.failedCalls, group.cancelledCalls)}
      />
      <StatRow label="Characters" value={formatTokens(group.charsIn)} />
      <StatRow label="Audio produced" value={formatDurationMs(group.audioOutMs)} />
      <StatRow label="First-audio latency" value={formatDurationMs(group.avgTtftMs)} />
      <StatRow label="Time" value={formatDurationMs(group.timeMs)} />
      <StatRow label="Estimated cost" value={formatCostSummary(group.cost)} />
      <CostFootnote group={group} />
    </div>
  );
}

function DecisionDetailSummary({ detail }: { detail: DecisionDetail }) {
  const modelChoice = detail.modelChoice ?? "";
  const confidence =
    typeof detail.confidence === "number" && Number.isFinite(detail.confidence)
      ? detail.confidence
      : null;
  const threshold =
    typeof detail.threshold === "number" && Number.isFinite(detail.threshold)
      ? detail.threshold
      : null;
  const probabilities = Object.entries(detail.probabilities ?? {}).filter(
    (entry): entry is [string, number] =>
      typeof entry[1] === "number" && Number.isFinite(entry[1]),
  );
  const refusal = detail.refusal ?? "";
  const responseId = detail.responseId ?? "";
  const model = detail.model ?? "";
  const provider = detail.provider ?? "";
  const hasAny =
    modelChoice !== "" ||
    confidence != null ||
    probabilities.length > 0 ||
    refusal !== "" ||
    responseId !== "" ||
    model !== "" ||
    provider !== "";
  if (!hasAny) {
    return null;
  }
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      {modelChoice !== "" && <StatRow label="Model choice" value={modelChoice} />}
      {confidence != null && (
        <StatRow
          label="Confidence"
          value={
            threshold != null
              ? `${formatPercentPrecise(confidence, 1)} vs threshold ${formatPercentPrecise(threshold, 1)}`
              : formatPercentPrecise(confidence, 1)
          }
        />
      )}
      {probabilities.length > 0 && (
        <div className="flex min-w-0 flex-col gap-0.5 text-[11px]">
          <span className="text-muted-foreground">Probabilities</span>
          <div className="flex min-w-0 flex-wrap gap-x-2 gap-y-0.5 tabular-nums text-foreground">
            {probabilities.map(([name, value]) => (
              <span key={name} className="whitespace-nowrap">
                {name} {formatPercentPrecise(value, 1)}
              </span>
            ))}
          </div>
        </div>
      )}
      {refusal !== "" && (
        <p className="text-[11px] break-words text-muted-foreground">
          Refusal: <span className="text-foreground">{refusal}</span>
        </p>
      )}
      {model !== "" && <StatRow label="Model" value={model} />}
      {provider !== "" && <StatRow label="Provider" value={provider} />}
      {responseId !== "" && (
        <p className="text-[11px] break-all text-muted-foreground">
          Response ID: <span className="font-mono text-foreground">{responseId}</span>
        </p>
      )}
    </div>
  );
}

function DecisionCallItem({ call }: { call: DecisionCall }) {
  const detail = call.detail ?? null;
  const responseJson = detail?.responseJson ?? "";
  return (
    <li className="flex min-w-0 flex-col gap-1.5">
      <p className="text-[11px] leading-snug break-words text-muted-foreground">
        {formatDecisionCallMeta(call)}
      </p>
      {detail && <DecisionDetailSummary detail={detail} />}
      {responseJson !== "" ? (
        <pre className="overflow-x-auto rounded-md bg-muted/40 p-2 font-mono text-[11px] leading-snug">
          {formatPrettyJson(responseJson)}
        </pre>
      ) : (
        <p className="text-[11px] text-muted-foreground">
          No provider response recorded for this call.
        </p>
      )}
    </li>
  );
}

function DecisionCalls({ group }: { group: MessageKindUsage }) {
  const decisions = group.decisions ?? [];
  if (decisions.length === 0) {
    return (
      <div className="flex min-w-0 flex-col gap-1">
        <StatRow
          label="Calls"
          value={countWithOutcomes(group.calls, group.failedCalls, group.cancelledCalls)}
        />
        <StatRow
          label="Tokens"
          value={group.tokensKnown ? formatTokens(group.tokens.total) : UNKNOWN}
        />
        <StatRow label="Time" value={formatDurationMs(group.timeMs)} />
        <StatRow label="Estimated cost" value={formatCostSummary(group.cost)} />
        <CostFootnote group={group} />
        <Footnote>No provider response recorded for this call.</Footnote>
      </div>
    );
  }
  return (
    <ul className="flex min-w-0 flex-col gap-2">
      {decisions.map((call, index) => (
        <DecisionCallItem key={`${call.recordId}-${index}`} call={call} />
      ))}
    </ul>
  );
}

function KindUsageBody({
  group,
  reply,
}: {
  group: MessageKindUsage | null;
  reply: MessageStatsData | null;
}) {
  if (group === null) {
    return reply ? (
      <MessageStatsDetail stats={reply} sectionHeadingLevel="h6" framed={false} />
    ) : null;
  }
  switch (group.kind) {
    case "llm":
      return reply ? (
        <MessageStatsDetail stats={reply} sectionHeadingLevel="h6" framed={false} />
      ) : (
        <LlmCompact group={group} />
      );
    case "stt":
      return <SttRows group={group} />;
    case "tts":
      return <TtsRows group={group} />;
    case "decision":
      return <DecisionCalls group={group} />;
    default:
      return <LlmCompact group={group} />;
  }
}

export interface UsageMessagesBlockState {
  messages: UsageMessage[] | null;
  unattributed: MessageKindUsage[];
  loading: boolean;
  error: string | null;
  olderCursor: string;
  newerCursor: string;
  loadingOlder: boolean;
  loadingNewer: boolean;
  olderError: string | null;
  newerError: string | null;
  onRetry: () => void | Promise<void>;
  onLoadOlder: () => void | Promise<void>;
  onLoadNewer: () => void | Promise<void>;
}

export function StatsMessagesBlock({
  messages,
  unattributed: unattributedSource,
  loading,
  error,
  olderCursor,
  newerCursor,
  loadingOlder,
  loadingNewer,
  olderError,
  newerError,
  onRetry,
  onLoadOlder,
  onLoadNewer,
  profileKind,
  profileId,
  profileModel,
}: UsageMessagesBlockState & {
  profileKind?: string;
  profileId?: string;
  profileModel?: string;
}) {
  const [openIds, setOpenIds] = useState<Set<string>>(() => new Set());
  const [retryingDiagnostic, setRetryingDiagnostic] = useState<string | null>(null);
  const profilesSnapshot = useProfilesStore((state) => state.snapshot);
  const soundTags = useMemo(() => collectSoundTags(profilesSnapshot), [profilesSnapshot]);
  const scope = useMemo<ProfileScope | null>(
    () =>
      profileKind !== undefined && profileId !== undefined && profileModel !== undefined
        ? { kind: profileKind, profileId, model: profileModel }
        : null,
    [profileKind, profileId, profileModel],
  );
  const rows = useMemo(
    () => (messages ? buildMessageRows(messages, scope) : []),
    [messages, scope],
  );
  const unattributed = useMemo(
    () =>
      scope
        ? unattributedSource.filter((group) => matchesScope(group, scope))
        : unattributedSource,
    [unattributedSource, scope],
  );
  const unattributedCallCount = unattributed.reduce((sum, group) => sum + group.calls, 0);

  const toggle = (key: string) => {
    setOpenIds((current) => {
      const next = new Set(current);
      if (next.has(key)) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };

  const emptyState = (
    <p className="text-xs text-muted-foreground">No messages with statistics in this scope yet.</p>
  );

  const diagnostic = error ?? (loading ? retryingDiagnostic : null);
  const retrying = retryingDiagnostic !== null && loading;
  const handleRetry = (): void => {
    if (error !== null) {
      setRetryingDiagnostic(error);
    }
    void Promise.resolve(onRetry()).finally(() => {
      setRetryingDiagnostic(null);
    });
  };

  let body: ReactNode;
  if (diagnostic !== null) {
    body = (
      <ErrorNotice
        operation="statistics.messages"
        diagnostic={diagnostic}
        onRetry={handleRetry}
        retrying={retrying}
      />
    );
  } else if (loading && messages === null) {
    body = (
      <p className="flex items-center gap-2 text-xs text-muted-foreground" role="status">
        <Loader2 className="size-3.5 animate-spin" aria-hidden />
        Loading messages…
      </p>
    );
  } else if (
    (messages === null || messages.length === 0) &&
    unattributed.length === 0 &&
    olderCursor === "" &&
    newerCursor === ""
  ) {
    body = emptyState;
  } else {
    const pagingControls = (
      <>
        {(olderCursor !== "" || loadingOlder || olderError !== null) && (
          <div className="flex flex-col gap-1">
            {olderError !== null ? (
              <ErrorNotice
                operation="statistics.messages"
                diagnostic={olderError}
                onRetry={() => void onLoadOlder()}
                retrying={loadingOlder}
              />
            ) : (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-fit"
                onClick={() => void onLoadOlder()}
                disabled={loadingOlder}
                aria-busy={loadingOlder || undefined}
              >
                {loadingOlder ? "Loading older messages…" : "Load older messages"}
              </Button>
            )}
          </div>
        )}
        {(newerCursor !== "" || loadingNewer || newerError !== null) && (
          <div className="flex flex-col gap-1">
            {newerError !== null ? (
              <ErrorNotice
                operation="statistics.messages"
                diagnostic={newerError}
                onRetry={() => void onLoadNewer()}
                retrying={loadingNewer}
              />
            ) : (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-fit"
                onClick={() => void onLoadNewer()}
                disabled={loadingNewer}
                aria-busy={loadingNewer || undefined}
              >
                {loadingNewer ? "Loading newer messages…" : "Load newer messages"}
              </Button>
            )}
          </div>
        )}
      </>
    );
    body = (
      <div className="flex min-w-0 flex-col gap-2">
        {pagingControls}
        {rows.length === 0 ? (
          emptyState
        ) : (
          <div className="max-h-80 min-w-0 overflow-y-auto overscroll-contain rounded-md border bg-background/40 p-1.5 pr-2">
            <ul className="flex min-w-0 flex-col gap-1.5">
              {rows.map(({ message, sections }) => {
                const key = `message:${message.messageId}`;
                const open = openIds.has(key);
                const displayText = messageDisplayText(message, soundTags);
                const muted = message.status === "cancelled" || message.status === "failed";
                return (
                  <li key={message.messageId} className="min-w-0">
                    <StatAccordion
                      open={open}
                      onToggle={() => toggle(key)}
                      regionLabel={`Message ${message.messageId} statistics`}
                      headerLeft={
                        <span
                          className="min-w-0 flex-1 truncate font-mono text-[11px] text-foreground"
                          title={message.messageId}
                        >
                          {message.messageId || UNKNOWN}
                        </span>
                      }
                      headerRight={
                        <time
                          dateTime={message.createdAt}
                          className="shrink-0 text-[11px] tabular-nums text-muted-foreground"
                        >
                          {formatMessageDateTime(message.createdAt)}
                        </time>
                      }
                    >
                      {displayText.trim() === "" ? (
                        <p className="text-xs text-muted-foreground">No text.</p>
                      ) : (
                        <p
                          className={cn(
                            "text-xs leading-relaxed break-words whitespace-pre-wrap",
                            muted ? "text-muted-foreground" : "text-foreground",
                          )}
                        >
                          {displayText}
                        </p>
                      )}
                      {sections.map((section) => (
                        <section key={section.key} className="flex min-w-0 flex-col gap-1.5">
                          <h5 className="flex min-w-0 items-center gap-1.5 text-[11px] font-medium text-muted-foreground">
                            <KindGlyph
                              kind={section.kind}
                              className={cn(
                                "size-3 shrink-0",
                                TONE_TEXT[kindTone(section.kind)],
                              )}
                            />
                            <span className="min-w-0 truncate" title={section.label}>
                              {section.label}
                            </span>
                          </h5>
                          <KindUsageBody group={section.group} reply={section.reply} />
                        </section>
                      ))}
                    </StatAccordion>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
        {unattributed.length > 0 && (
          <div className="flex min-w-0 flex-col gap-1.5">
            <h4 className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
              All-time unattributed calls ({unattributedCallCount})
            </h4>
            <ul className="flex min-w-0 flex-col gap-1.5">
              {unattributed.map((group) => {
                const key = `unattributed:${group.kind}:${group.profileId}:${group.model}`;
                const open = openIds.has(key);
                const label = formatModelRef(group.kind, group.profileId, group.model);
                return (
                  <li key={key} className="min-w-0">
                    <StatAccordion
                      open={open}
                      onToggle={() => toggle(key)}
                      regionLabel={`${label} statistics`}
                      headerLeft={
                        <span className="flex min-w-0 flex-1 items-center gap-1.5">
                          <KindGlyph
                            kind={group.kind}
                            className={cn("size-3 shrink-0", TONE_TEXT[kindTone(group.kind)])}
                          />
                          <span
                            className="min-w-0 truncate text-[11px] text-foreground"
                            title={label}
                          >
                            {label}
                          </span>
                        </span>
                      }
                      headerRight={
                        <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">
                          {countWithOutcomes(group.calls, group.failedCalls, group.cancelledCalls)}
                        </span>
                      }
                    >
                      <KindUsageBody group={group} reply={null} />
                    </StatAccordion>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    );
  }

  return (
    <SectionCard
      title="Messages"
      icon={MessageSquare}
      action={
        messages !== null ? (
          <span className="text-[11px] tabular-nums text-muted-foreground">
            Loaded page · {rows.length} {rows.length === 1 ? "message" : "messages"}
          </span>
        ) : undefined
      }
    >
      {body}
    </SectionCard>
  );
}
