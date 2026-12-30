import { test } from "node:test";
import assert from "node:assert/strict";
import { BUILTIN_TOOLS } from "../src/pages/settings/builtinTools.ts";

test("built-in tool catalog lists the six built-ins with unique IDs", () => {
  assert.deepEqual(
    BUILTIN_TOOLS.map((tool) => tool.id),
    [
      "datetime",
      "read_file",
      "list_directory",
      "open_application",
      "clipboard",
      "system_info",
    ],
  );
  assert.equal(new Set(BUILTIN_TOOLS.map((tool) => tool.id)).size, 6);
  for (const tool of BUILTIN_TOOLS) {
    assert.ok(tool.name.trim().length > 0, tool.id);
    assert.ok(tool.description.trim().length > 0, tool.id);
    assert.equal("enabled" in tool, false, tool.id);
    assert.equal("permission" in tool, false, tool.id);
  }
});

test("clipboard disclosure states Windows clipboard access, provider exposure and local history persistence", () => {
  const clipboard = BUILTIN_TOOLS.find((tool) => tool.id === "clipboard");
  assert.ok(clipboard);
  assert.match(clipboard.description, /Windows system clipboard/);
  assert.match(clipboard.description, /on demand/);
  assert.match(clipboard.note ?? "", /model provider/);
  assert.match(clipboard.note ?? "", /local chat history/);
  assert.match(clipboard.note ?? "", /tool call and result/);
});
