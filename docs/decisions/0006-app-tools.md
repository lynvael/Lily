# ADR-0006: App Tools via LLM Function Calling

Status: Accepted (2026-12-23); exchange ownership on `create_conversation` partially superseded by
[ADR-0023](0023-move-exchange-on-create-conversation.md) (2026-12-27: the complete current
exchange moves to the new conversation at successful tool execution); tool construction, registry
and execution ownership amended by [ADR-0025](0025-standalone-tools.md) (2026-12-28: standalone
`internal/tools` and `conversation/ports.ToolExecutor`; `WithTools`/`AppTool` removed from
conversation)
Date: 2026-12-23

## Context

The owner decided that the model itself can start a new dialogue/topic: a new conversation is created by an app tool (`create_conversation`) called by the model from context, for ordinary chats (text and voice). The same mechanism is the extension point for future "app tools" (actions on the application), but no concrete future tools are invented in the MVP.

Creating a conversation on a heuristic (keywords, title patterns, "new topic" detection) is brittle, language-dependent and cannot use the model's understanding of the dialogue. Providers we target (OpenAI-compatible Chat Completions) support function calling natively, including streaming tool-call deltas.

## Decision

**LLM port.** Extend `conversation/ports`:

- `ChatRequest.Tools []ToolDefinition` (`Name`, `Description`, JSON Schema `Parameters`); empty slice = no tools.
- `ChatChunk.ToolCalls []ToolCallDelta` carries streamed tool-call fragments: `Index`, `ID` (first fragment), `Name` (first fragment), `ArgumentsDelta`; the adapter maps provider deltas as they arrive.
- `ChatMessage` gains `ToolCallID`, `Name` and `ToolCalls []ToolCall` (for the assistant's tool-call request message and the `tool` result message); `Name` is optional tool-name metadata carried on tool-result messages and is not serialized for a `tool` message; `domain.RoleTool = "tool"` is valid in a provider request, not as a visible `Conversation` message.
- `FinishToolCalls = "tool_calls"` on the final chunk signals that the model requests tool execution; `conversation/app` accumulates `ArgumentsDelta` by `Index` into complete `ToolCall{ID, Name, Arguments}` and validates that `Arguments` is JSON.

**OpenAI-compatible adapter.** When `ChatRequest.Tools` is non-empty, the adapter sends `tools: [{type: "function", function: {name, description, parameters}}]` (and `tool_choice: "auto"`) in the Chat Completions request; it parses streaming `delta.tool_calls[]` (`index`, `id`, `function.name`, `function.arguments`) into `ChatChunk.ToolCalls`. A `tool` role message is serialized with only `role`, `tool_call_id` and `content` (`ChatMessage.Name` is not sent). A provider that rejects unknown fields/tools surfaces `ErrUnsupportedCapability` (or `ErrInvalidRequest` as mapped from the provider response), not a silent fallback.

**Execution in `conversation/app`.** Tools are app-level capabilities:

```go
type AppTool interface {
    Definition() ports.ToolDefinition
    Execute(ctx context.Context, call ports.ToolCall) (ToolResult, error)
}
type ToolResult struct {
    Content string       // returned to the LLM as the tool message content
    IsError bool
    Events  []ReplyEvent // emitted on the active reply stream when the tool succeeds
}
```

A `ToolRegistry` is created **once** in `conversation/app.NewService`: the built-in `create_conversation` is registered there by default, and the optional `WithTools(registry)` Functional Option provides an overlay whose tools can shadow built-ins. It is not assembled in the composition root and not per-turn. The registry lists tool definitions for every `SendMessage` request and looks up tools by name. When a tool succeeds, its `ToolResult.Events` are emitted on the active reply stream; terminal kinds (`done`/`failed`/`cancelled`) in `ToolResult.Events` are filtered out and logged with a warning (tools cannot terminate the reply stream). The tool loop is bounded (max 4 tool rounds per user message):

1. Send the request with tool definitions; stream text deltas as before and collect tool calls. Text streamed in a tool-call round stays a visible part of the same assistant message: its deltas are emitted (`ReplyDelta`) and saved as they arrive, and the round's text also goes into the transient assistant tool-call message (`Content` alongside `ToolCalls`).
2. On `FinishToolCalls`, execute each tool (unknown tool / invalid arguments / tool failure is returned to the model as an error tool result, not as a user-facing failure), append the assistant tool-call message and `tool` result messages to the transient turn history, and open another `ChatModel.Stream`.
3. The final assistant message is completed once in the `Conversation` aggregate with the text streamed across all rounds (mixed content from tool-call rounds plus the final answer); `ReplyDone` carries that concatenated text. Only the assistant tool-call message and the `tool` result messages in the follow-up requests are transient: they are not persisted in the aggregate/SQLite and do not appear in the chat history. Exceeding the round limit fails the reply (`ReplyFailed`). A stream that ends with accumulated tool-call fragments but without `FinishToolCalls`, or a `FinishToolCalls` chunk with no calls, also moves the reply to `ReplyFailed` instead of completing and silently dropping the calls.

**Built-in tool `create_conversation`.** Parameters JSON Schema: `{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`. It is stateless: on success it creates a conversation through the normal application path (`conversation/app` + repository; empty title defaults to `"New conversation"`, overlong/invalid title → error tool result) and returns `{"conversationId":"...","title":"..."}` as the tool result, with `ReplyConversationCreated` (`ConversationID`, `Title`) in `ToolResult.Events`. The tool loop emits that event on the active stream as soon as the tool succeeds; the UI maps it to the Wails event `conversation.created {conversationId, title}`. The field is part of `ReplyEvent` so in-process consumers see it too: `voice/app` emits `VoiceConversationCreated` (mapped to the same `conversation.created`), switches the session target to the new `conversationId` and emits `voice.state` with it. The conversation where the user asked stays the origin of the current exchange; subsequent user turns (text or voice) use the new conversation. *(Partially superseded by [ADR-0023](0023-move-exchange-on-create-conversation.md) (2026-12-27): the complete current exchange belongs to the new conversation, for text and voice; see ADR-0023.)* No other app tools are implemented in the MVP; future tools use the same registry and descriptors without changing the port shape (the future OpenCode integration is planned as such a tool/subagent, [product-decisions.md](../product-decisions.md) item 14).

## Alternatives considered

- **Heuristics (keywords/title/number of messages)** — rejected: brittle, language-dependent, cannot judge context; false positives create stray conversations.
- **UI-side tool calling** — rejected: business logic and data stay in Go; the same creation must work for text chat, voice and integrations.
- **Separate planner model for tools** — rejected: extra latency/cost for every message; the main model knows the context and can call tools natively. (The voice arbiter is a separate concern — [ADR-0007](0007-barge-in-arbiter.md), [ADR-0010](0010-decision-model-arbiter.md).)
- **A dedicated "new conversation" UI/API action only** — rejected: the requirement is that the model decides by context, not the user pressing a button.
- **Persisting tool-call/tool-result messages in the conversation** — rejected for the MVP: visible history pollution, extra domain/schema surface; transient turn history is enough and matches how the reply is built.
- **Unbounded tool loop** — rejected: risk of infinite loops/cost; bounded rounds with `ReplyFailed`.

## Consequences

- Simpler: one standard OpenAI-compatible mechanism for all app tools; creation applies uniformly to text, voice and integrations; the UI receives a single `conversation.created` event and can select the new conversation.
- More complex: `ChatModel`/`ChatChunk`/`ChatMessage` gain tool fields; `conversation/app` owns a bounded tool loop and the single registry (built-in + `WithTools` overlay); providers without tool-calling support fail explicitly; tool execution side effects happen mid-stream (conversation created before the reply finishes); tool events travel through `ToolResult.Events` with terminal kinds filtered.
- Mixed content: text streamed in a tool-call round stays a visible part of the same assistant message (deltas are emitted and persisted as they arrive, the assistant message is completed once); only the assistant tool-call message and the tool-result messages in follow-up requests are transient. Cancellation between rounds or during tool `Execute` cancels the reply (`ReplyCancelled`) without a follow-up round.
- Fail-closed tool streams: accumulated tool-call fragments without `FinishToolCalls`, or `FinishToolCalls` without calls, turn the reply into `ReplyFailed` (the calls are never silently dropped).
- Voice: when a tool creates a conversation during a voice turn, the session target switches to the new `conversationId`; the current reply finishes in the origin conversation. *(Partially superseded by [ADR-0023](0023-move-exchange-on-create-conversation.md) (2026-12-27): the complete current exchange moves to the new conversation and the reply finishes there.)*
- Tests: the tool loop (mixed content, cancellation between rounds and during `Execute`, unfinished tool-call EOF → `ReplyFailed`, round limit), `create_conversation` (success, invalid title/arguments, unknown tool), the registry created once in `NewService` with `WithTools` shadowing, tool `Events` emitted and terminal tool events skipped, OpenAI adapter `tools`/`delta.tool_calls` mapping and `conversation.created` events ([testing.md](../standards/testing.md)).

See [ports.md](../architecture/ports.md), [domain-model.md](../architecture/domain-model.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [engines.md](../architecture/engines.md), [project-structure.md](../architecture/project-structure.md), [product-decisions.md](../product-decisions.md).
