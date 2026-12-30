import { useId, type ReactNode } from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "cn";
import type {
  ActivityEntryStatus,
  ActivitySummaryItem,
  ActivitySummaryRun,
  ReplyActivityMember,
  ReplyActivityModel,
  ReplyActivityRow,
} from "./activityModel";
import { formatPrettyJson } from "../statsFormat";
import { useActivityExpansion, type ActivityExpansionController } from "./useActivityExpansion";
import { useCopyFeedback } from "./useCopyFeedback";

const ROW_CLASS =
  "flex min-h-[34px] w-full min-w-0 items-center gap-2 rounded-sm px-1 py-1.5 text-left text-sm transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none";
const CHEVRON_CLASS =
  "size-3.5 shrink-0 text-muted-foreground transition-transform duration-150 motion-reduce:transition-none";

function statusClass(status: ActivityEntryStatus | null): string {
  if (status === "failed") {
    return "text-destructive";
  }
  if (status === "running") {
    return "text-foreground";
  }
  return "text-muted-foreground";
}

function SummaryRunView({ run }: { run: ActivitySummaryRun }) {
  const tone =
    run.tone === "value"
      ? "text-foreground tabular-nums"
      : run.tone === "error"
        ? "text-destructive tabular-nums"
        : run.tone === "mono"
          ? "font-mono text-foreground"
          : "text-muted-foreground";
  return <span className={cn("whitespace-pre", tone)}>{run.text}</span>;
}

function SummaryItemView({ item }: { item: ActivitySummaryItem }) {
  return (
    <span className="inline">
      {item.runs.map((run, index) => (
        <SummaryRunView key={index} run={run} />
      ))}
    </span>
  );
}

function RowStatus({
  status,
  statusLabel,
}: {
  status: ActivityEntryStatus | null;
  statusLabel: string | null;
}) {
  if (status === null || status === "completed" || statusLabel === null) {
    return null;
  }
  return (
    <span className={cn("shrink-0 text-xs", statusClass(status))}>{statusLabel}</span>
  );
}

function CallLabel({ name, count }: { name: string; count?: number }) {
  return (
    <span className="flex min-w-0 flex-1 items-center gap-1.5">
      <span className="shrink-0 text-muted-foreground">Call</span>
      <span className="min-w-0 truncate font-mono text-foreground" title={name}>
        {name}
      </span>
      {count !== undefined && count > 1 && (
        <span className="shrink-0 text-muted-foreground tabular-nums">×{count}</span>
      )}
    </span>
  );
}

function RowLabel({ row }: { row: ReplyActivityRow }) {
  if (row.kind === "action") {
    return <CallLabel name={row.label} count={row.count} />;
  }
  return (
    <span className="flex min-w-0 flex-1 items-center gap-1.5">
      <span
        className={cn(
          "shrink-0",
          row.monospace ? "font-mono text-foreground" : "text-muted-foreground",
        )}
      >
        {row.label}
      </span>
      {row.preview !== null && (
        <span className="min-w-0 truncate text-muted-foreground" title={row.preview}>
          {row.preview}
        </span>
      )}
    </span>
  );
}

function CopyTextButton({ text, target }: { text: string; target: string }) {
  const { copyState, copy } = useCopyFeedback();
  const copied = copyState === "copied";
  const failed = copyState === "failed";
  const baseLabel = `Copy ${target}`;
  return (
    <span className="inline-flex items-center gap-1">
      <button
        type="button"
        onClick={() => copy(text)}
        aria-label={failed ? "Copy failed, try again" : baseLabel}
        title={failed ? "Copy failed" : baseLabel}
        className={cn(
          "rounded px-1 py-0.5 text-xs text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
          failed && "text-destructive hover:text-destructive",
        )}
      >
        {copied ? "Copied" : failed ? "Copy failed" : "Copy"}
      </button>
      <span role="status" aria-live="polite" className="sr-only">
        {copied ? "Copied to clipboard" : failed ? "Copy failed" : ""}
      </span>
    </span>
  );
}

function copyTargetForText(kind: ReplyActivityMember["kind"]): string {
  if (kind === "reasoning") {
    return "thought";
  }
  if (kind === "commentary") {
    return "commentary";
  }
  return "activity";
}

function DetailRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-baseline gap-2">
      <span className="w-20 shrink-0 text-xs text-muted-foreground">{label}</span>
      <span className="min-w-0 flex-1">{children}</span>
    </div>
  );
}

function ActivityDetail({
  member,
  regionLabel,
}: {
  member: ReplyActivityMember;
  regionLabel: string;
}) {
  const hasMeta =
    member.statusLabel !== null || member.durationText !== null || member.error !== null;
  const hasContent =
    hasMeta ||
    member.text !== null ||
    member.arguments !== null ||
    member.result !== null ||
    member.truncated;
  return (
    <div
      role="region"
      aria-label={regionLabel}
      className="mt-1 flex min-w-0 flex-col gap-2 pb-2 pl-2 pr-1 text-sm"
    >
      {!hasContent && <p className="text-muted-foreground">No details available.</p>}
      {hasMeta && (
        <div className="flex min-w-0 flex-col gap-0.5">
          {member.statusLabel !== null && (
            <DetailRow label="Status">
              <span className={statusClass(member.status)}>{member.statusLabel}</span>
            </DetailRow>
          )}
          {member.durationText !== null && (
            <DetailRow label="Duration">
              <span className="tabular-nums text-foreground">{member.durationText}</span>
            </DetailRow>
          )}
          {member.error !== null && (
            <DetailRow label="Error">
              <span className="break-words whitespace-pre-wrap text-destructive">
                {member.error}
              </span>
            </DetailRow>
          )}
        </div>
      )}
      {member.text !== null && (
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
              {member.kind === "reasoning" ? "Thought" : "Text"}
            </span>
            <CopyTextButton text={member.text} target={copyTargetForText(member.kind)} />
          </div>
          <p className="max-h-48 overflow-y-auto break-words whitespace-pre-wrap text-muted-foreground">
            {member.text}
          </p>
        </div>
      )}
      {member.arguments !== null && (
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
              Arguments
            </span>
            <CopyTextButton text={member.arguments} target="arguments" />
          </div>
          <pre className="max-h-40 overflow-auto font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-foreground">
            {formatPrettyJson(member.arguments)}
          </pre>
        </div>
      )}
      {member.result !== null && (
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
              Result
            </span>
            <CopyTextButton text={member.result} target="result" />
          </div>
          <pre className="max-h-40 overflow-auto font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-foreground">
            {formatPrettyJson(member.result)}
          </pre>
        </div>
      )}
      {member.truncated && (
        <p className="text-xs text-warning">Tool payload truncated</p>
      )}
    </div>
  );
}

function MemberRow({
  member,
  index,
  groupLabel,
  expansion,
}: {
  member: ReplyActivityMember;
  index: number;
  groupLabel: string;
  expansion: ActivityExpansionController;
}) {
  const bodyId = useId();
  const open = expansion.isDetailExpanded(member.id);
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-label={`${groupLabel} call ${index + 1}`}
        aria-expanded={open}
        aria-controls={open ? bodyId : undefined}
        onClick={() => expansion.toggleDetail(member.id)}
        className={ROW_CLASS}
      >
        <span
          aria-hidden="true"
          className="shrink-0 text-xs text-muted-foreground tabular-nums"
        >
          #{index + 1}
        </span>
        <CallLabel name={member.label} />
        <RowStatus status={member.status} statusLabel={member.statusLabel} />
        <ChevronDown
          className={cn(CHEVRON_CLASS, open && "rotate-180")}
          aria-hidden
        />
      </button>
      {open && (
        <div id={bodyId}>
          <ActivityDetail
            member={member}
            regionLabel={`${groupLabel} call ${index + 1} details`}
          />
        </div>
      )}
    </div>
  );
}

function ActivityRow({
  row,
  expansion,
}: {
  row: ReplyActivityRow;
  expansion: ActivityExpansionController;
}) {
  if (row.grouped) {
    return <GroupedActivityRow row={row} expansion={expansion} />;
  }
  const member = row.members[0];
  if (member === undefined) {
    return null;
  }
  return <SingleActivityRow row={row} member={member} expansion={expansion} />;
}

function GroupedActivityRow({
  row,
  expansion,
}: {
  row: ReplyActivityRow;
  expansion: ActivityExpansionController;
}) {
  const bodyId = useId();
  const open = expansion.isGroupExpanded(row.id);
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? bodyId : undefined}
        onClick={() => expansion.toggleGroup(row.id)}
        className={ROW_CLASS}
      >
        <RowLabel row={row} />
        <RowStatus status={row.status} statusLabel={row.statusLabel} />
        <ChevronDown
          className={cn(CHEVRON_CLASS, open && "rotate-180")}
          aria-hidden
        />
      </button>
      {open && (
        <div
          id={bodyId}
          role="region"
          aria-label={`${row.label} calls`}
          className="mt-0.5 flex min-w-0 flex-col gap-0.5 pl-3"
        >
          {row.members.map((member, index) => (
            <MemberRow
              key={member.id}
              member={member}
              index={index}
              groupLabel={row.label}
              expansion={expansion}
            />
          ))}
        </div>
      )}
    </div>
  );
}

function SingleActivityRow({
  row,
  member,
  expansion,
}: {
  row: ReplyActivityRow;
  member: ReplyActivityMember;
  expansion: ActivityExpansionController;
}) {
  const bodyId = useId();
  const open = expansion.isDetailExpanded(member.id);
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? bodyId : undefined}
        onClick={() => expansion.toggleDetail(member.id)}
        className={ROW_CLASS}
      >
        <RowLabel row={row} />
        <RowStatus status={row.status} statusLabel={row.statusLabel} />
        <ChevronDown
          className={cn(CHEVRON_CLASS, open && "rotate-180")}
          aria-hidden
        />
      </button>
      {open && (
        <div id={bodyId}>
          <ActivityDetail member={member} regionLabel={`${member.label} details`} />
        </div>
      )}
    </div>
  );
}

export function ReplyActivity({ model }: { model: ReplyActivityModel }) {
  const bodyId = useId();
  const expansion = useActivityExpansion(model.messageId);
  if (!model.visible) {
    return null;
  }
  const errorItem = model.summary.find((item) => item.key === "errors");
  const mainItems = model.summary.filter((item) => item.key !== "errors");
  return (
    <div className="w-full max-w-[85%]" aria-live="off">
      <button
        type="button"
        aria-expanded={expansion.summaryExpanded}
        aria-controls={expansion.summaryExpanded ? bodyId : undefined}
        onClick={expansion.toggleSummary}
        aria-label={model.summaryText}
        title={model.summaryText}
        className="inline-flex max-w-full min-h-[34px] items-center gap-1.5 rounded-sm px-1 py-1.5 text-left text-sm text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {mainItems.length > 0 && (
          <span className="min-w-0 truncate">
            {mainItems.map((item, index) => (
              <span key={item.key} className="inline">
                {index > 0 && <span className="mx-1.5 text-muted-foreground">·</span>}
                <SummaryItemView item={item} />
              </span>
            ))}
          </span>
        )}
        {errorItem !== undefined && (
          <span className="inline-flex shrink-0 items-center gap-1.5">
            {mainItems.length > 0 && (
              <span className="text-muted-foreground" aria-hidden="true">
                ·
              </span>
            )}
            <SummaryItemView item={errorItem} />
          </span>
        )}
        <ChevronDown
          className={cn(CHEVRON_CLASS, expansion.summaryExpanded && "rotate-180")}
          aria-hidden
        />
      </button>
      {expansion.summaryExpanded && (
        <div id={bodyId} role="region" aria-label="Reply activity" className="mt-0.5">
          <ul className="ml-1.5 flex min-w-0 flex-col gap-0.5 border-l border-border pl-3">
            {model.rows.map((row) => (
              <li key={row.id} className="min-w-0">
                <ActivityRow row={row} expansion={expansion} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
