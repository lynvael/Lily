import { test } from "node:test";
import assert from "node:assert/strict";
import type { SystemInstruction } from "../src/shared/api/backend.ts";
import {
  MAX_INSTRUCTION_CONTENT_BYTES,
  MAX_INSTRUCTION_NAME_RUNES,
  MAX_INSTRUCTIONS,
  canAddInstruction,
  instructionContentBytes,
  moveInstructionOrder,
  validateInstructionDraft,
} from "../src/entities/instruction/instructionsState.ts";

function instruction(id: string): SystemInstruction {
  return { id, name: id, content: `content ${id}`, enabled: true };
}

test("instruction validation mirrors backend trim, name length and content byte rules", () => {
  const empty = validateInstructionDraft({ name: "  ", content: "\n", enabled: true });
  assert.equal(empty.valid, false);
  assert.equal(empty.nameError, "Name is required.");
  assert.equal(empty.contentError, "Content is required.");

  const valid = validateInstructionDraft({
    name: "  Style  ",
    content: "  Be concise.  ",
    enabled: false,
  });
  assert.equal(valid.valid, true);
  assert.equal(valid.trimmedName, "Style");
  assert.equal(valid.trimmedContent, "Be concise.");

  const maxName = "a".repeat(MAX_INSTRUCTION_NAME_RUNES);
  assert.equal(
    validateInstructionDraft({ name: maxName, content: "ok", enabled: true }).valid,
    true,
  );
  const tooLongName = validateInstructionDraft({
    name: `${maxName}b`,
    content: "ok",
    enabled: true,
  });
  assert.equal(tooLongName.valid, false);
  assert.equal(tooLongName.nameError, "Name must be at most 100 characters.");

  const token = "😀";
  const overRunes = token.repeat(MAX_INSTRUCTION_NAME_RUNES) + token;
  assert.equal(
    validateInstructionDraft({ name: overRunes, content: "ok", enabled: true }).nameError,
    "Name must be at most 100 characters.",
  );
});

test("instruction content limit is checked in UTF-8 bytes after trimming", () => {
  const maxAscii = "a".repeat(MAX_INSTRUCTION_CONTENT_BYTES);
  assert.equal(instructionContentBytes(maxAscii), MAX_INSTRUCTION_CONTENT_BYTES);
  assert.equal(
    validateInstructionDraft({ name: "n", content: `  ${maxAscii}  `, enabled: true })
      .valid,
    true,
  );

  const overAscii = validateInstructionDraft({
    name: "n",
    content: `${maxAscii}b`,
    enabled: true,
  });
  assert.equal(overAscii.valid, false);
  assert.equal(overAscii.contentError, "Content must be at most 16384 bytes.");

  const multibyte = "é".repeat(MAX_INSTRUCTION_CONTENT_BYTES / 2);
  assert.equal(
    validateInstructionDraft({ name: "n", content: multibyte, enabled: true }).valid,
    true,
  );
  const overMultibyte = validateInstructionDraft({
    name: "n",
    content: `${multibyte}é`,
    enabled: true,
  });
  assert.equal(overMultibyte.valid, false);
  assert.equal(overMultibyte.contentError, "Content must be at most 16384 bytes.");
});

test("moveInstructionOrder swaps adjacent ids and rejects boundary or missing ids", () => {
  const list = [instruction("a"), instruction("b"), instruction("c")];
  assert.deepEqual(moveInstructionOrder(list, "b", "up"), ["b", "a", "c"]);
  assert.deepEqual(moveInstructionOrder(list, "b", "down"), ["a", "c", "b"]);
  assert.equal(moveInstructionOrder(list, "a", "up"), null);
  assert.equal(moveInstructionOrder(list, "c", "down"), null);
  assert.equal(moveInstructionOrder(list, "missing", "up"), null);
  assert.deepEqual(list.map((item) => item.id), ["a", "b", "c"]);
});

test("canAddInstruction stops at the backend limit", () => {
  assert.equal(canAddInstruction(0), true);
  assert.equal(canAddInstruction(MAX_INSTRUCTIONS - 1), true);
  assert.equal(canAddInstruction(MAX_INSTRUCTIONS), false);
});
