export const FAILURE_OPERATIONS = [
  "history.load",
  "reply.generate",
  "reply.cancel",
  "message.send",
  "settings.load",
  "settings.refresh",
  "settings.save",
  "profiles.load",
  "profiles.save",
  "profiles.delete",
  "secret.set",
  "secret.clear",
  "tools.load",
  "tools.toggle",
  "mcp.load",
  "mcp.reload",
  "mcp.trust",
  "mcp.reconnect",
  "mcp.toggle",
  "mcp.tool",
  "instructions.load",
  "instructions.save",
  "instructions.delete",
  "instructions.reorder",
  "audio.devices",
  "audio.monitor",
  "audio.volume",
  "statistics.summary",
  "statistics.messages",
  "voice.status",
  "voice.runtime",
  "voice.stopPlayback",
  "journal.init",
  "journal.read",
  "journal.level",
  "journal.location",
  "startup",
] as const;

export type FailureOperation = (typeof FAILURE_OPERATIONS)[number];

export interface UiFailure {
  operation: FailureOperation;
  diagnostic?: string;
}

export interface FailureCopy {
  explanation: string;
  action: string;
}

export const UNKNOWN_FAILURE_COPY: FailureCopy = {
  explanation: "Something went wrong.",
  action: "Try again. If it continues, check the Journal for details.",
};

const FAILURE_COPY: Record<FailureOperation, FailureCopy> = {
  "history.load": {
    explanation: "Could not load the dialogue history.",
    action: "Try again. If it still fails, check the Journal for details.",
  },
  "reply.generate": {
    explanation: "Lily could not finish the reply.",
    action: "Check the selected model profile in Settings, then send your message again.",
  },
  "reply.cancel": {
    explanation: "Could not stop the reply.",
    action: "Press Stop again.",
  },
  "message.send": {
    explanation: "Could not send the message.",
    action: "Try sending it again.",
  },
  "settings.load": {
    explanation: "Could not load the settings.",
    action: "Try again. If it still fails, check the Journal for details.",
  },
  "settings.refresh": {
    explanation: "Could not refresh the settings.",
    action: "Try again to load the current values.",
  },
  "settings.save": {
    explanation: "Could not save the settings.",
    action: "Try saving the failed changes again.",
  },
  "profiles.load": {
    explanation: "Could not load the engine profiles.",
    action: "Try again.",
  },
  "profiles.save": {
    explanation: "Could not save the profile.",
    action: "Try again.",
  },
  "profiles.delete": {
    explanation: "Could not delete the profile.",
    action: "Try again.",
  },
  "secret.set": {
    explanation: "Could not save the API key.",
    action: "Try again, and check that the system keyring is available if it still fails.",
  },
  "secret.clear": {
    explanation: "Could not clear the saved API key.",
    action: "Try again.",
  },
  "tools.load": {
    explanation: "Could not load the tool settings.",
    action: "Try again. If it still fails, check the Journal for details.",
  },
  "tools.toggle": {
    explanation: "Could not change the global tool switch.",
    action: "Try again.",
  },
  "mcp.load": {
    explanation: "Could not load the MCP servers.",
    action: "Try again. If it still fails, check the Journal for details.",
  },
  "mcp.reload": {
    explanation: "Could not reload the MCP configuration.",
    action: "Check the MCP section of config.json, then reload again.",
  },
  "mcp.trust": {
    explanation: "Could not confirm trust for this MCP server.",
    action: "Review the current configuration and try again.",
  },
  "mcp.reconnect": {
    explanation: "Could not reconnect the MCP server.",
    action: "Try again.",
  },
  "mcp.toggle": {
    explanation: "Could not change the MCP switch.",
    action: "Try again.",
  },
  "mcp.tool": {
    explanation: "Could not change the MCP tool switch.",
    action: "Try again.",
  },
  "instructions.load": {
    explanation: "Could not load the instructions.",
    action: "Try again.",
  },
  "instructions.save": {
    explanation: "Could not save the instruction.",
    action: "Try again.",
  },
  "instructions.delete": {
    explanation: "Could not delete the instruction.",
    action: "Try again.",
  },
  "instructions.reorder": {
    explanation: "Could not change the instruction order.",
    action: "Try again.",
  },
  "audio.devices": {
    explanation: "Could not load the audio devices.",
    action: "Try again.",
  },
  "audio.monitor": {
    explanation: "Could not run the microphone level monitor.",
    action: "Try again or choose another input device.",
  },
  "audio.volume": {
    explanation: "Could not change the playback volume.",
    action: "Try setting the volume again.",
  },
  "statistics.summary": {
    explanation: "Could not load the dialogue statistics.",
    action: "Try again.",
  },
  "statistics.messages": {
    explanation: "Could not load the per-message statistics.",
    action: "Try again.",
  },
  "voice.status": {
    explanation: "Could not load the voice status.",
    action: "Try again.",
  },
  "voice.runtime": {
    explanation: "The voice session reported an error.",
    action: "Check the selected voice profiles and audio devices in Settings, then try again.",
  },
  "voice.stopPlayback": {
    explanation: "Could not stop Lily's speech.",
    action: "Try again from the voice controls.",
  },
  "journal.init": {
    explanation: "Could not initialize the Journal.",
    action: "Try again. If it still fails, check the application log.",
  },
  "journal.read": {
    explanation: "Could not read the Journal log.",
    action: "Try again.",
  },
  "journal.level": {
    explanation: "Could not change the recording level.",
    action: "Try again.",
  },
  "journal.location": {
    explanation: "Could not open the log file location.",
    action: "Try again, or check that the log file exists.",
  },
  startup: {
    explanation: "Lily could not start.",
    action: "Check the details, then restart the application.",
  },
};

export function failureCopy(operation: FailureOperation): FailureCopy {
  if (Object.prototype.hasOwnProperty.call(FAILURE_COPY, operation)) {
    return FAILURE_COPY[operation];
  }
  return UNKNOWN_FAILURE_COPY;
}

export function explainFailure(failure: UiFailure): FailureCopy {
  return failureCopy(failure.operation);
}

/** Builds a failure from a caught error without leaking non-message fields. */
export function uiFailureFrom(operation: FailureOperation, error: unknown): UiFailure {
  const diagnostic = extractDiagnostic(error);
  return diagnostic === undefined ? { operation } : { operation, diagnostic };
}

export const MAX_DIAGNOSTIC_CODE_POINTS = 2048;
const DIAGNOSTIC_TRUNCATION_SUFFIX = "\n… (truncated)";

/** Keeps only an original message string; never serializes objects, stacks or metadata. */
export function extractDiagnostic(error: unknown): string | undefined {
  let message: string;
  if (error instanceof Error) {
    message = error.message;
  } else if (typeof error === "string") {
    message = error;
  } else {
    return undefined;
  }

  const trimmed = message.trim();
  if (trimmed === "" || trimmed === "Unknown error") {
    return undefined;
  }

  const codePoints = Array.from(message);
  if (codePoints.length <= MAX_DIAGNOSTIC_CODE_POINTS) {
    return message;
  }

  const suffix = Array.from(DIAGNOSTIC_TRUNCATION_SUFFIX);
  return (
    codePoints.slice(0, MAX_DIAGNOSTIC_CODE_POINTS - suffix.length).join("") +
    DIAGNOSTIC_TRUNCATION_SUFFIX
  );
}
