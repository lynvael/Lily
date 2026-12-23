# ADR-0006: App Tools via LLM Function Calling

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

The owner decided that the model itself can start a new dialogue/topic: a new conversation is created by an app tool (`create_conversation`) called by the model from context, for ordinary chats (text and voice). The same mechanism is the extension point for future "app tools" (actions on the application), but no concrete future tools are invented in the MVP.

Creating a conversation on a heuristic (keywords, title patterns, "new topic" detection) is brittle, language-dependent and cannot use the model's understanding of the dialogue. Providers we target (OpenAI-compatible Chat Completions) support function calling natively, including streaming tool-call deltas.

## Decision

**LLM port.** Extend `conversation/ports`:

- `ChatRequest.Tools []ToolDefinition` (`Name`, `Description`, JSON Schema `Parameters`); empty slice = no tools.
- `ChatChunk.ToolCalls []ToolCallDelta` carries streamed tool-call fragments: `Index`, `ID` (first fragment), `Name` (first fragment), `ArgumentsDelta`; the adapter maps provider deltas as they arrive.
- `ChatMessage` gains `ToolCallID`, `Name` and `ToolCalls []ToolCall` (for the assistant's tool-call request message and the `tool` result message); `domain.RoleTool = "tool"` is valid in a provider request, not as a visible `Conversation` message.
- `FinishToolCalls = "tool_calls"` on the final chunk signals that the model requests tool execution; `conversation/app` accumulates `ArgumentsDelta` by `Index` into complete `ToolCall{ID, Name, Arguments}` and validates that `Arguments` is JSON.

**OpenAI-compatible adapter.** When `ChatRequest.Tools` is non-empty, the adapter sends `tools: [{type: "function", function: {name, description, parameters}}]` (and `tool_choice: "auto"`) in the Chat Completions request; it parses streaming `delta.tool_calls[]` (`index`, `id`, `function.name`, `function.arguments`) into `ChatChunk.ToolCalls`. A `tool` role message is serialized with `tool_call_id` and `content`. A provider that rejects unknown fields/tools surfaces `ErrUnsupportedCapability` (or `ErrInvalidRequest` as mapped from the provider response), not a silent fallback.

**Execution in `conversation/app`.** Tools are app-level capabilities:

```go
type AppTool interface {
    Definition() ports.ToolDefinition
    Execute(ctx context.Context, call ports.ToolCall) (ToolResult, error)
}
type ToolResult struct {
    Content string // returned to the LLM as the tool message content
    IsError bool
}
```

A `ToolRegistry` (built in the composition root, passed to `conversation/app` by Functional Options; built-in `create_conversation` registered by default) lists tool definitions for every `SendMessage` request and looks up tools by name. The tool loop is bounded (max 4 tool rounds per user message):

1. Send the request with tool definitions; stream text deltas as before and collect tool calls.
2. On `FinishToolCalls`, execute each tool (unknown tool / invalid arguments / tool failure is returned to the model as an error tool result, not as a user-facing failure), append the assistant tool-call message and `tool` result messages to the transient turn history, and open another `ChatModel.Stream`.
3. The final assistant text is recorded once in the `Conversation` aggregate as a normal assistant message. Intermediate assistant tool-call messages and tool results are transient: they are not persisted in the aggregate/SQLite and do not appear in the chat history. Exceeding the round limit fails the reply (`ReplyFailed`).

**Built-in tool `create_conversation`.** Parameters JSON Schema: `{"type":"object","properties":{"title":{"type":"string","maxLength":200}},"required":["title"]}`. On success it creates a conversation through the normal application path (`conversation/app` + repository; empty title defaults to `"New conversation"`, overlong/invalid title → error tool result) and returns `{"conversationId":"...","title":"..."}` as the tool result. As soon as the conversation is created, the stream emits `ReplyConversationCreated` (`ConversationID`, `Title`) — the UI maps it to the Wails event `conversation.created {conversationId, title}`. The field is added to `ReplyEvent` so in-process consumers see it too: `voice/app` switches the session target to the new `conversationId` and emits `voice.state` with it. The conversation where the user asked stays the origin of the current exchange; subsequent user turns (text or voice) use the new conversation. No other app tools are implemented in the MVP; future tools use the same registry and descriptors without changing the port shape.

## Alternatives considered

- **Heuristics (keywords/title/number of messages)** — rejected: brittle, language-dependent, cannot judge context; false positives create stray conversations.
- **UI-side tool calling** — rejected: business logic and data stay in Go; the same creation must work for text chat, voice and integrations.
- **Separate planner model for tools** — rejected: extra latency/cost for every message; the main model knows the context and can call tools natively. (The voice arbiter is a separate concern — [ADR-0007](0007-barge-in-arbiter.md).)
- **A dedicated "new conversation" UI/API action only** — rejected: the requirement is that the model decides by context, not the user pressing a button.
- **Persisting tool-call/tool-result messages in the conversation** — rejected for the MVP: visible history pollution, extra domain/schema surface; transient turn history is enough and matches how the reply is built.
- **Unbounded tool loop** — rejected: risk of infinite loops/cost; bounded rounds with `ReplyFailed`.

## Consequences

- Simpler: one standard OpenAI-compatible mechanism for all app tools; creation applies uniformly to text, voice and integrations; the UI receives a single `conversation.created` event and can select the new conversation.
- More complex: `ChatModel`/`ChatChunk`/`ChatMessage` gain tool fields; `conversation/app` owns a bounded tool loop and registry; providers without tool-calling support fail explicitly; tool execution side effects happen mid-stream (conversation created before the reply finishes).
- Voice: when a tool creates a conversation during a voice turn, the session target switches to the new `conversationId`; the current reply finishes in the origin conversation.
- Tests: the tool loop, `create_conversation` (success, invalid title, unknown tool, round limit), OpenAI adapter `tools`/`delta.tool_calls` mapping and `conversation.created` events ([testing.md](../standards/testing.md)).

See [ports.md](../architecture/ports.md), [domain-model.md](../architecture/domain-model.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [engines.md](../architecture/engines.md), [project-structure.md](../architecture/project-structure.md), [product-decisions.md](../product-decisions.md).
