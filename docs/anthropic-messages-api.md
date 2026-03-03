# Anthropic Messages API Specification

> Reference for implementing Anthropic-compatible API proxy in cursor2api.

## 1. Endpoint

```
POST /v1/messages
```

## 2. Authentication

```http
x-api-key: sk-ant-...
# OR
Authorization: Bearer sk-ant-...
```

Required headers:
```http
Content-Type: application/json
anthropic-version: 2023-06-01
```

## 3. Request Body

### Required Fields

| Field | Type | Description |
|-------|------|-------------|
| `model` | string | Model ID (e.g. `claude-opus-4-6`, `claude-sonnet-4-6`) |
| `messages` | array | Conversation messages |
| `max_tokens` | integer | Max output tokens (1–200000) |

### Optional Fields

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `system` | string \| array | — | System prompt (separate from messages) |
| `temperature` | float | 1.0 | 0.0–2.0 |
| `top_p` | float | — | 0.0–1.0, nucleus sampling |
| `top_k` | integer | — | Top-k sampling |
| `stream` | boolean | false | Enable SSE streaming |
| `stop_sequences` | array[string] | — | Custom stop sequences (max 5) |
| `metadata` | object | — | Custom metadata (`user_id`, etc.) |
| `tools` | array[Tool] | — | Tool definitions |
| `tool_choice` | object | — | Tool selection strategy |
| `thinking` | object | — | Extended thinking config |

### Message Structure

```json
{
  "role": "user" | "assistant",
  "content": "string" | [ContentBlock]
}
```

**Key difference from OpenAI**: System prompt is a separate top-level `system` field, NOT a message with `role: "system"`.

### Content Block Types

**Text:**
```json
{"type": "text", "text": "string"}
```

**Image (user only):**
```json
{
  "type": "image",
  "source": {
    "type": "base64",
    "media_type": "image/jpeg" | "image/png" | "image/gif" | "image/webp",
    "data": "base64_string"
  }
}
```

**Tool Use (assistant):**
```json
{
  "type": "tool_use",
  "id": "toolu_...",
  "name": "tool_name",
  "input": {}
}
```

**Tool Result (user):**
```json
{
  "type": "tool_result",
  "tool_use_id": "toolu_...",
  "content": "string" | [ContentBlock],
  "is_error": false
}
```

**Thinking (assistant):**
```json
{"type": "thinking", "thinking": "string"}
```

### Tool Definition

```json
{
  "name": "string",
  "description": "string",
  "input_schema": {
    "type": "object",
    "properties": {},
    "required": []
  }
}
```

### Tool Choice

```json
{"type": "auto"}        // Model decides
{"type": "any"}         // Force tool use
{"type": "tool", "name": "specific_tool"}  // Force specific tool
```

### Extended Thinking

```json
{
  "type": "enabled",
  "budget_tokens": 10000   // 5000–120000
}
```

## 4. Response (Non-Streaming)

```json
{
  "id": "msg_...",
  "type": "message",
  "role": "assistant",
  "content": [
    {"type": "text", "text": "..."},
    {"type": "tool_use", "id": "toolu_...", "name": "...", "input": {}},
    {"type": "thinking", "thinking": "..."}
  ],
  "model": "claude-opus-4-6",
  "stop_reason": "end_turn" | "max_tokens" | "tool_use" | "stop_sequence",
  "stop_sequence": null,
  "usage": {
    "input_tokens": 25,
    "output_tokens": 15,
    "cache_creation_input_tokens": 0,
    "cache_read_input_tokens": 0
  }
}
```

### Stop Reasons

| Anthropic | Meaning | OpenAI Equivalent |
|-----------|---------|-------------------|
| `end_turn` | Natural stop | `stop` |
| `max_tokens` | Hit limit | `length` |
| `tool_use` | Tool called | `tool_calls` |
| `stop_sequence` | Hit stop seq | `stop` |

## 5. Streaming (SSE) Format

SSE format: `event: {type}\ndata: {json}\n\n`

### Event Sequence

1. `message_start` → full message shell with empty content
2. Per content block:
   - `content_block_start` → block type + index
   - `content_block_delta` (repeated) → incremental content
   - `content_block_stop` → block finished
3. `message_delta` → stop_reason + final usage
4. `message_stop` → stream complete
5. `ping` → keep-alive (interleaved)

### Event Details

**message_start:**
```json
event: message_start
data: {
  "type": "message_start",
  "message": {
    "id": "msg_...",
    "type": "message",
    "role": "assistant",
    "content": [],
    "model": "claude-opus-4-6",
    "stop_reason": null,
    "stop_sequence": null,
    "usage": {"input_tokens": 25, "output_tokens": 1}
  }
}
```

**content_block_start (text):**
```json
event: content_block_start
data: {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}
```

**content_block_start (tool_use):**
```json
event: content_block_start
data: {"type": "content_block_start", "index": 1, "content_block": {"type": "tool_use", "id": "toolu_...", "name": "tool_name", "input": {}}}
```

**content_block_start (thinking):**
```json
event: content_block_start
data: {"type": "content_block_start", "index": 0, "content_block": {"type": "thinking", "thinking": ""}}
```

**content_block_delta (text_delta):**
```json
event: content_block_delta
data: {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "Hello"}}
```

**content_block_delta (input_json_delta):**
```json
event: content_block_delta
data: {"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta", "partial_json": "{\"loc"}}
```

**content_block_delta (thinking_delta):**
```json
event: content_block_delta
data: {"type": "content_block_delta", "index": 0, "delta": {"type": "thinking_delta", "thinking": "Let me think..."}}
```

**content_block_stop:**
```json
event: content_block_stop
data: {"type": "content_block_stop", "index": 0}
```

**message_delta:**
```json
event: message_delta
data: {"type": "message_delta", "delta": {"stop_reason": "end_turn", "stop_sequence": null}, "usage": {"output_tokens": 15}}
```

**message_stop:**
```json
event: message_stop
data: {"type": "message_stop"}
```

**ping:**
```json
event: ping
data: {"type": "ping"}
```

## 6. Error Format

```json
{
  "type": "error",
  "error": {
    "type": "invalid_request_error" | "authentication_error" | "rate_limit_error" | "api_error" | "overloaded_error",
    "message": "string"
  }
}
```

| HTTP Status | Error Type |
|-------------|------------|
| 400 | `invalid_request_error` |
| 401 | `authentication_error` |
| 429 | `rate_limit_error` |
| 500 | `api_error` |
| 529 | `overloaded_error` |

## 7. Key Differences from OpenAI

| Aspect | Anthropic | OpenAI |
|--------|-----------|--------|
| System prompt | Separate `system` field | `role: "system"` message |
| Max tokens | **Required** | Optional |
| Auth header | `x-api-key` (primary) | `Authorization: Bearer` |
| Streaming events | Named event types (`message_start`, etc.) | Single `data:` format with delta objects |
| Tool schema field | `input_schema` | `parameters` |
| Stop reason: done | `end_turn` | `stop` |
| Stop reason: tools | `tool_use` | `tool_calls` |
| Content blocks | Array of typed blocks | Single string or function_call |
| Thinking | Native `thinking` block type | Not available |
| Response wrapper | `type: "message"` | `object: "chat.completion"` |
| SSE terminator | `message_stop` event | `data: [DONE]` |
