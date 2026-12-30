import { test } from "node:test";
import assert from "node:assert/strict";
import {
  FAILURE_OPERATIONS,
  MAX_DIAGNOSTIC_CODE_POINTS,
  UNKNOWN_FAILURE_COPY,
  explainFailure,
  extractDiagnostic,
  failureCopy,
  uiFailureFrom,
  type FailureOperation,
} from "../src/shared/lib/uiFailure.ts";

function hasLoneSurrogate(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(i + 1);
      if (!(next >= 0xdc00 && next <= 0xdfff)) {
        return true;
      }
      i += 1;
    } else if (code >= 0xdc00 && code <= 0xdfff) {
      return true;
    }
  }
  return false;
}

test("every failure operation has complete explanation and action wording", () => {
  assert.equal(new Set(FAILURE_OPERATIONS).size, FAILURE_OPERATIONS.length);

  for (const operation of FAILURE_OPERATIONS) {
    const copy = failureCopy(operation);
    assert.ok(copy.explanation.trim().length > 0, operation);
    assert.ok(copy.action.trim().length > 0, operation);
    assert.notDeepEqual(copy, UNKNOWN_FAILURE_COPY, operation);
    assert.match(copy.explanation, /\.$/, operation);
    assert.match(copy.action, /\.$/, operation);
  }
});

test("mapping covers representative operation boundaries", () => {
  assert.deepEqual(failureCopy("history.load"), {
    explanation: "Could not load the dialogue history.",
    action: "Try again. If it still fails, check the Journal for details.",
  });
  assert.deepEqual(failureCopy("message.send"), {
    explanation: "Could not send the message.",
    action: "Try sending it again.",
  });
  assert.deepEqual(failureCopy("reply.generate"), {
    explanation: "Lily could not finish the reply.",
    action: "Check the selected model profile in Settings, then send your message again.",
  });
  assert.deepEqual(failureCopy("reply.cancel"), {
    explanation: "Could not stop the reply.",
    action: "Press Stop again.",
  });
  assert.deepEqual(failureCopy("voice.runtime"), {
    explanation: "The voice session reported an error.",
    action: "Check the selected voice profiles and audio devices in Settings, then try again.",
  });
  assert.deepEqual(failureCopy("voice.stopPlayback"), {
    explanation: "Could not stop Lily's speech.",
    action: "Try again from the voice controls.",
  });
  assert.deepEqual(failureCopy("settings.save"), {
    explanation: "Could not save the settings.",
    action: "Try saving the failed changes again.",
  });
  assert.deepEqual(failureCopy("statistics.messages"), {
    explanation: "Could not load the per-message statistics.",
    action: "Try again.",
  });
  assert.deepEqual(failureCopy("journal.location"), {
    explanation: "Could not open the log file location.",
    action: "Try again, or check that the log file exists.",
  });
  assert.deepEqual(failureCopy("startup"), {
    explanation: "Lily could not start.",
    action: "Check the details, then restart the application.",
  });
  assert.deepEqual(failureCopy("mcp.trust"), {
    explanation: "Could not confirm trust for this MCP server.",
    action: "Review the current configuration and try again.",
  });
  assert.deepEqual(failureCopy("instructions.save"), {
    explanation: "Could not save the instruction.",
    action: "Try again.",
  });
});

test("unknown and non-own operations fall back to the generic wording", () => {
  for (const operation of ["unknown", "auth.invalid", "constructor", "__proto__", "toString"]) {
    assert.deepEqual(
      failureCopy(operation as FailureOperation),
      UNKNOWN_FAILURE_COPY,
      operation,
    );
    assert.deepEqual(
      explainFailure({ operation: operation as FailureOperation }),
      UNKNOWN_FAILURE_COPY,
      operation,
    );
  }
  assert.ok(UNKNOWN_FAILURE_COPY.explanation.trim().length > 0);
  assert.ok(UNKNOWN_FAILURE_COPY.action.trim().length > 0);
});

test("explanations never infer causes from diagnostic text", () => {
  const misleadingDiagnostics = [
    "401 Unauthorized: invalid api key",
    "429 Too Many Requests: quota exceeded, rate limit reached",
    "network timeout: dial tcp 127.0.0.1:443: ECONNREFUSED",
    "insufficient_quota: billing required",
    "SyntaxError: Unexpected token < in JSON at position 0",
    "500 Internal Server Error",
  ];

  for (const operation of FAILURE_OPERATIONS) {
    const baseline = explainFailure({ operation });
    for (const diagnostic of misleadingDiagnostics) {
      const copy = explainFailure({ operation, diagnostic });
      assert.deepEqual(copy, baseline, `${operation}: ${diagnostic}`);
      assert.ok(!copy.explanation.includes(diagnostic));
      assert.ok(!copy.action.includes(diagnostic));
    }
  }

  assert.deepEqual(
    explainFailure({
      operation: "unknown" as FailureOperation,
      diagnostic: "401 Unauthorized: invalid api key",
    }),
    UNKNOWN_FAILURE_COPY,
  );
});

test("diagnostic extraction takes only an original message string", () => {
  assert.equal(extractDiagnostic(new Error("provider said no")), "provider said no");
  assert.equal(extractDiagnostic(new TypeError("bad type")), "bad type");
  assert.equal(extractDiagnostic("plain diagnostic"), "plain diagnostic");

  assert.equal(extractDiagnostic(new Error("")), undefined);
  assert.equal(extractDiagnostic(""), undefined);
  assert.equal(extractDiagnostic("   \n\t "), undefined);
  assert.equal(extractDiagnostic(undefined), undefined);
  assert.equal(extractDiagnostic(null), undefined);
  assert.equal(extractDiagnostic(42), undefined);
  assert.equal(extractDiagnostic(true), undefined);
  assert.equal(extractDiagnostic(Symbol("secret")), undefined);
  assert.equal(extractDiagnostic(["array"]), undefined);
  assert.equal(extractDiagnostic({ message: "plain object message" }), undefined);
  assert.equal(extractDiagnostic({ error: "nested error" }), undefined);
});

test("diagnostic extraction ignores stacks, headers, causes and other fields", () => {
  const error = Object.assign(new Error("only the message"), {
    stack: "STACK-SECRET-LINE",
    headers: { Authorization: "Bearer HEADER-SECRET" },
    cause: "CAUSE-SECRET",
    input: "INPUT-SECRET",
  });
  const extracted = extractDiagnostic(error);
  assert.equal(extracted, "only the message");
  assert.ok(extracted !== undefined && !extracted.includes("SECRET"));
});

test("diagnostic extraction rejects the synthetic Unknown error text", () => {
  assert.equal(extractDiagnostic("Unknown error"), undefined);
  assert.equal(extractDiagnostic("  Unknown error  "), undefined);
  assert.equal(extractDiagnostic(new Error("Unknown error")), undefined);
});

test("long diagnostics are capped by code points with a truncation marker", () => {
  const exact = "a".repeat(MAX_DIAGNOSTIC_CODE_POINTS);
  assert.equal(extractDiagnostic(exact), exact);

  const over = "a".repeat(MAX_DIAGNOSTIC_CODE_POINTS + 100);
  const capped = extractDiagnostic(over);
  assert.ok(capped !== undefined);
  assert.ok(Array.from(capped).length <= MAX_DIAGNOSTIC_CODE_POINTS);
  assert.ok(capped.startsWith("a"));
  assert.match(capped, /truncated/i);
  assert.notEqual(capped, over);
});

test("diagnostic capping never splits Unicode code points", () => {
  const emoji = "😀".repeat(MAX_DIAGNOSTIC_CODE_POINTS + 10);
  const capped = extractDiagnostic(emoji);
  assert.ok(capped !== undefined);
  assert.ok(Array.from(capped).length <= MAX_DIAGNOSTIC_CODE_POINTS);
  assert.equal(hasLoneSurrogate(capped), false);
  assert.match(capped, /truncated/i);
});

test("diagnostic text stays raw for plain escaping by the view", () => {
  const raw = "<b>bold</b> https://example.test [link](target)\nsecond line";
  assert.equal(extractDiagnostic(raw), raw);
  assert.equal(extractDiagnostic(new Error(raw)), raw);
});

test("uiFailureFrom keeps only the operation and bounded diagnostic", () => {
  assert.deepEqual(uiFailureFrom("reply.generate", new Error("provider said no")), {
    operation: "reply.generate",
    diagnostic: "provider said no",
  });
  assert.deepEqual(uiFailureFrom("history.load", "plain failure"), {
    operation: "history.load",
    diagnostic: "plain failure",
  });
  assert.deepEqual(uiFailureFrom("message.send", new Error("")), {
    operation: "message.send",
  });
  assert.deepEqual(uiFailureFrom("voice.status", "Unknown error"), {
    operation: "voice.status",
  });
  assert.deepEqual(uiFailureFrom("voice.runtime", { message: "not a string" }), {
    operation: "voice.runtime",
  });

  const long = uiFailureFrom("reply.cancel", "a".repeat(MAX_DIAGNOSTIC_CODE_POINTS + 50));
  assert.ok(long.diagnostic !== undefined);
  assert.ok(Array.from(long.diagnostic).length <= MAX_DIAGNOSTIC_CODE_POINTS);
  assert.match(long.diagnostic, /truncated/i);
});
