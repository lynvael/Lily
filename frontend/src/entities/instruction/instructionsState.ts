import type { SystemInstruction } from "../../shared/api/backend";

export const MAX_INSTRUCTION_NAME_RUNES = 100;
export const MAX_INSTRUCTION_CONTENT_BYTES = 16 * 1024;
export const MAX_INSTRUCTIONS = 64;

export interface InstructionDraft {
  name: string;
  content: string;
  enabled: boolean;
}

export interface InstructionValidation {
  trimmedName: string;
  trimmedContent: string;
  nameError: string | null;
  contentError: string | null;
  valid: boolean;
}

const textEncoder = new TextEncoder();

export function instructionContentBytes(text: string): number {
  return textEncoder.encode(text).length;
}

export function validateInstructionDraft(draft: InstructionDraft): InstructionValidation {
  const trimmedName = draft.name.trim();
  const trimmedContent = draft.content.trim();
  const nameError =
    trimmedName === ""
      ? "Name is required."
      : [...trimmedName].length > MAX_INSTRUCTION_NAME_RUNES
        ? `Name must be at most ${MAX_INSTRUCTION_NAME_RUNES} characters.`
        : null;
  const contentError =
    trimmedContent === ""
      ? "Content is required."
      : instructionContentBytes(trimmedContent) > MAX_INSTRUCTION_CONTENT_BYTES
        ? `Content must be at most ${MAX_INSTRUCTION_CONTENT_BYTES} bytes.`
        : null;
  return {
    trimmedName,
    trimmedContent,
    nameError,
    contentError,
    valid: nameError === null && contentError === null,
  };
}

export function canAddInstruction(count: number): boolean {
  return count < MAX_INSTRUCTIONS;
}

export function moveInstructionOrder(
  instructions: SystemInstruction[],
  id: string,
  direction: "up" | "down",
): string[] | null {
  const index = instructions.findIndex((instruction) => instruction.id === id);
  if (index < 0) {
    return null;
  }
  const target = direction === "up" ? index - 1 : index + 1;
  if (target < 0 || target >= instructions.length) {
    return null;
  }
  const ids = instructions.map((instruction) => instruction.id);
  const swapped = ids[target];
  ids[target] = ids[index];
  ids[index] = swapped;
  return ids;
}
