import { useEffect, useId, useMemo, useState, type FormEvent } from "react";
import { ArrowDown, ArrowUp, Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import { ErrorNotice } from "../../components/common/ErrorNotice";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { Switch } from "../../components/ui/switch";
import { Textarea } from "../../components/ui/textarea";
import type { SystemInstruction } from "../../lib/backend";
import { uiFailureFrom, type UiFailure } from "../../lib/uiFailure";
import {
  MAX_INSTRUCTIONS,
  canAddInstruction,
  validateInstructionDraft,
} from "../../stores/instructionsState";
import { useInstructionsStore } from "../../stores/instructionsStore";

interface InstructionValues {
  name: string;
  content: string;
  enabled: boolean;
}

interface InstructionFormProps {
  mode: "create" | "edit";
  initial?: SystemInstruction;
  busy: boolean;
  onSubmit: (values: InstructionValues) => Promise<void>;
  onCancel: () => void;
}

function InstructionForm({
  mode,
  initial,
  busy,
  onSubmit,
  onCancel,
}: InstructionFormProps) {
  const formId = useId();
  const headingId = `${formId}-heading`;
  const nameId = `${formId}-name`;
  const contentId = `${formId}-content`;
  const enabledId = `${formId}-enabled`;
  const nameErrorId = `${formId}-name-error`;
  const contentErrorId = `${formId}-content-error`;
  const enabledHintId = `${formId}-enabled-hint`;

  const [name, setName] = useState(initial?.name ?? "");
  const [content, setContent] = useState(initial?.content ?? "");
  const [enabled, setEnabled] = useState(initial?.enabled ?? true);
  const [touched, setTouched] = useState({ name: false, content: false });
  const [submitted, setSubmitted] = useState(false);
  const [failure, setFailure] = useState<UiFailure | null>(null);

  const validation = useMemo(
    () => validateInstructionDraft({ name, content, enabled }),
    [name, content, enabled],
  );
  const nameError = submitted || touched.name ? validation.nameError : null;
  const contentError = submitted || touched.content ? validation.contentError : null;

  const handleSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setSubmitted(true);
    if (!validation.valid || busy) {
      return;
    }
    setFailure(null);
    try {
      await onSubmit({
        name: validation.trimmedName,
        content: validation.trimmedContent,
        enabled,
      });
    } catch (caught) {
      setFailure(uiFailureFrom("instructions.save", caught));
    }
  };

  return (
    <form
      aria-labelledby={headingId}
      onSubmit={(event) => void handleSubmit(event)}
      className="flex flex-col gap-3 rounded-lg border p-3"
    >
      <h3 id={headingId} className="text-sm font-medium">
        {mode === "create" ? "New instruction" : "Edit instruction"}
      </h3>

      <div className="flex flex-col gap-2">
        <Label htmlFor={nameId}>Name</Label>
        <Input
          id={nameId}
          value={name}
          onChange={(event) => {
            setName(event.target.value);
            setTouched((current) => ({ ...current, name: true }));
            setFailure(null);
          }}
          onBlur={() => setTouched((current) => ({ ...current, name: true }))}
          placeholder="Instruction name"
          disabled={busy}
          aria-invalid={nameError !== null || undefined}
          aria-describedby={nameError !== null ? nameErrorId : undefined}
        />
        {nameError !== null && (
          <p id={nameErrorId} className="text-xs text-destructive">
            {nameError}
          </p>
        )}
      </div>

      <div className="flex flex-col gap-2">
        <Label htmlFor={contentId}>Content</Label>
        <Textarea
          id={contentId}
          value={content}
          onChange={(event) => {
            setContent(event.target.value);
            setTouched((current) => ({ ...current, content: true }));
            setFailure(null);
          }}
          onBlur={() => setTouched((current) => ({ ...current, content: true }))}
          placeholder="Rules appended after Lily's System prompt…"
          rows={5}
          disabled={busy}
          aria-invalid={contentError !== null || undefined}
          aria-describedby={contentError !== null ? contentErrorId : undefined}
        />
        {contentError !== null && (
          <p id={contentErrorId} className="text-xs text-destructive">
            {contentError}
          </p>
        )}
      </div>

      <div className="flex items-start justify-between gap-4 rounded-md border bg-muted/30 p-3">
        <div className="flex flex-col gap-1">
          <Label htmlFor={enabledId}>Enabled</Label>
          <p id={enabledHintId} className="text-xs text-muted-foreground">
            Enabled instructions are added to the next reply.
          </p>
        </div>
        <Switch
          id={enabledId}
          checked={enabled}
          onCheckedChange={setEnabled}
          disabled={busy}
          aria-describedby={enabledHintId}
          className="mt-0.5"
        />
      </div>

      {failure !== null && (
        <ErrorNotice operation={failure.operation} diagnostic={failure.diagnostic} />
      )}

      <div className="flex items-center justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel} disabled={busy}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={busy} aria-busy={busy || undefined}>
          {busy && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
          {mode === "create" ? "Add instruction" : "Save instruction"}
        </Button>
      </div>
    </form>
  );
}

export function InstructionsSettingsSection() {
  const instructions = useInstructionsStore((state) => state.instructions);
  const loading = useInstructionsStore((state) => state.loading);
  const error = useInstructionsStore((state) => state.error);
  const mutating = useInstructionsStore((state) => state.mutating);
  const load = useInstructionsStore((state) => state.load);
  const refresh = useInstructionsStore((state) => state.refresh);
  const create = useInstructionsStore((state) => state.create);
  const update = useInstructionsStore((state) => state.update);
  const remove = useInstructionsStore((state) => state.remove);
  const setEnabled = useInstructionsStore((state) => state.setEnabled);
  const move = useInstructionsStore((state) => state.move);

  const [createOpen, setCreateOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [rowErrors, setRowErrors] = useState<Record<string, UiFailure>>({});
  const [reorderError, setReorderError] = useState<UiFailure | null>(null);

  useEffect(() => {
    void load();
  }, [load]);

  const setRowError = (id: string, failure: UiFailure | null): void => {
    setRowErrors((current) => {
      const next = { ...current };
      if (failure === null) {
        delete next[id];
      } else {
        next[id] = failure;
      }
      return next;
    });
  };

  const openCreate = (): void => {
    setCreateOpen(true);
    setEditingId(null);
    setConfirmDeleteId(null);
    setNotice(null);
    setReorderError(null);
  };

  const startEdit = (id: string): void => {
    setCreateOpen(false);
    setEditingId(id);
    setConfirmDeleteId(null);
    setNotice(null);
    setReorderError(null);
    setRowError(id, null);
  };

  const handleCreate = async (values: InstructionValues): Promise<void> => {
    await create(values.name, values.content, values.enabled);
    setCreateOpen(false);
    setNotice("Instruction added.");
  };

  const handleUpdate = async (id: string, values: InstructionValues): Promise<void> => {
    await update(id, values.name, values.content, values.enabled);
    setEditingId(null);
    setNotice("Instruction saved.");
  };

  const handleDelete = async (id: string): Promise<void> => {
    setRowError(id, null);
    setNotice(null);
    try {
      await remove(id);
      setConfirmDeleteId(null);
      setNotice("Instruction deleted.");
    } catch (caught) {
      setRowError(id, uiFailureFrom("instructions.delete", caught));
    }
  };

  const handleToggle = async (instruction: SystemInstruction, enabled: boolean): Promise<void> => {
    setRowError(instruction.id, null);
    setNotice(null);
    try {
      await setEnabled(instruction.id, enabled);
    } catch (caught) {
      setRowError(instruction.id, uiFailureFrom("instructions.save", caught));
    }
  };

  const handleMove = async (
    id: string,
    direction: "up" | "down",
  ): Promise<void> => {
    setReorderError(null);
    setNotice(null);
    try {
      await move(id, direction);
    } catch (caught) {
      setReorderError(uiFailureFrom("instructions.reorder", caught));
    }
  };

  const atLimit = instructions !== null && !canAddInstruction(instructions.length);
  const addDisabled = !instructions || mutating || createOpen || atLimit;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Instructions</CardTitle>
        <CardDescription>
          Ordered named rules appended after the System prompt from the Model tab. Enabled
          instructions apply in order from the next reply; the System prompt itself is
          unchanged.
        </CardDescription>
        <CardAction>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={openCreate}
            disabled={addDisabled}
          >
            <Plus aria-hidden />
            Add instruction
          </Button>
        </CardAction>
      </CardHeader>

      <CardContent className="flex flex-col gap-4">
        {loading && instructions === null && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 className="size-4 animate-spin" aria-hidden />
            Loading instructions…
          </p>
        )}

        {error !== null && (
          <ErrorNotice
            operation="instructions.load"
            diagnostic={error}
            onRetry={() => void refresh()}
            retrying={loading}
          />
        )}

        {instructions !== null && (
          <>
            {notice !== null && (
              <p role="status" className="text-xs text-muted-foreground">
                {notice}
              </p>
            )}

            {atLimit && (
              <p className="text-xs text-muted-foreground">
                At most {MAX_INSTRUCTIONS} instructions.
              </p>
            )}

            {reorderError !== null && (
              <ErrorNotice
                operation={reorderError.operation}
                diagnostic={reorderError.diagnostic}
                onDismiss={() => setReorderError(null)}
              />
            )}

            {instructions.length === 0 ? (
              <p className="text-xs text-muted-foreground">
                No instructions yet. Add an instruction to append reusable rules after
                Lily's System prompt.
              </p>
            ) : (
              <ol className="flex flex-col gap-2">
                {instructions.map((instruction, index) => {
                  const label = instruction.name.trim() || instruction.id;
                  if (editingId === instruction.id) {
                    return (
                      <li key={instruction.id}>
                        <InstructionForm
                          key={instruction.id}
                          mode="edit"
                          initial={instruction}
                          busy={mutating}
                          onSubmit={(values) => handleUpdate(instruction.id, values)}
                          onCancel={() => setEditingId(null)}
                        />
                      </li>
                    );
                  }
                  const isConfirming = confirmDeleteId === instruction.id;
                  const rowError = rowErrors[instruction.id];
                  return (
                    <li
                      key={instruction.id}
                      className="flex flex-col gap-2 rounded-lg border p-3"
                    >
                      <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-xs text-muted-foreground tabular-nums">
                              {index + 1}.
                            </span>
                            <span className="text-sm font-medium break-words">
                              {instruction.name}
                            </span>
                            <span className="rounded-full border px-2 py-0.5 text-xs text-muted-foreground">
                              {instruction.enabled ? "Enabled" : "Disabled"}
                            </span>
                          </div>
                          <p className="text-xs break-words whitespace-pre-wrap text-muted-foreground">
                            {instruction.content}
                          </p>
                        </div>

                        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
                          <div className="flex items-center gap-1">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-xs"
                              aria-label={`Move ${label} up`}
                              title="Move up"
                              disabled={index === 0 || mutating}
                              onClick={() => void handleMove(instruction.id, "up")}
                            >
                              <ArrowUp aria-hidden />
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-xs"
                              aria-label={`Move ${label} down`}
                              title="Move down"
                              disabled={index === instructions.length - 1 || mutating}
                              onClick={() => void handleMove(instruction.id, "down")}
                            >
                              <ArrowDown aria-hidden />
                            </Button>
                          </div>

                          <Switch
                            checked={instruction.enabled}
                            onCheckedChange={(checked) =>
                              void handleToggle(instruction, checked)
                            }
                            disabled={mutating}
                            aria-label={`Enable instruction ${label}`}
                          />

                          {isConfirming ? (
                            <div className="flex flex-wrap items-center justify-end gap-1.5">
                              <span className="text-xs text-muted-foreground">
                                Delete this instruction?
                              </span>
                              <Button
                                type="button"
                                variant="destructive"
                                size="xs"
                                onClick={() => void handleDelete(instruction.id)}
                                disabled={mutating}
                              >
                                {mutating && (
                                  <Loader2 className="size-3 animate-spin" aria-hidden />
                                )}
                                Delete
                              </Button>
                              <Button
                                type="button"
                                variant="outline"
                                size="xs"
                                onClick={() => {
                                  setConfirmDeleteId(null);
                                  setRowError(instruction.id, null);
                                }}
                                disabled={mutating}
                              >
                                Cancel
                              </Button>
                            </div>
                          ) : (
                            <>
                              <Button
                                type="button"
                                variant="outline"
                                size="xs"
                                onClick={() => startEdit(instruction.id)}
                                disabled={mutating}
                              >
                                <Pencil aria-hidden />
                                Edit
                              </Button>
                              <Button
                                type="button"
                                variant="ghost"
                                size="xs"
                                className="text-destructive hover:text-destructive"
                                onClick={() => {
                                  setConfirmDeleteId(instruction.id);
                                  setRowError(instruction.id, null);
                                }}
                                disabled={mutating}
                              >
                                <Trash2 aria-hidden />
                                Delete
                              </Button>
                            </>
                          )}
                        </div>
                      </div>

                      {rowError !== undefined && (
                        <ErrorNotice
                          operation={rowError.operation}
                          diagnostic={rowError.diagnostic}
                          onDismiss={() => setRowError(instruction.id, null)}
                        />
                      )}
                    </li>
                  );
                })}
              </ol>
            )}

            {createOpen && (
              <InstructionForm
                key="create"
                mode="create"
                busy={mutating}
                onSubmit={handleCreate}
                onCancel={() => setCreateOpen(false)}
              />
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
