# cursor2api

将 Cursor 编辑器的内置 AI 能力转换为标准 OpenAI / Anthropic API 接口，方便接入各类 AI 应用和工具。

## 功能

- **OpenAI 兼容接口** — `POST /v1/chat/completions`，支持 SSE 流式输出
- **Anthropic Messages 接口** — `POST /v1/messages`，支持 SSE 流式输出
- **模型列表** — `GET /v1/models`
- **Agent 模式** — 支持 Cursor 原生的 tool call 双向流
- **Thinking 模式** — 支持带思考过程的模型输出
- **HTTP/2** — 底层使用 HTTP/2 与 Cursor 服务通信
- **Docker 部署** — 提供多阶段构建的轻量镜像

## 快速开始

### 环境变量

| 变量 | 说明 | 默认值 |
|------|------|--------|
| `PORT` | 监听端口 | `3010` |
| `CURSOR_TOKEN` | Cursor 认证 token（`WorkosCursorSessionToken`） | — |
| `PROXY_ENABLED` | 是否启用代理 | `false` |
| `PROXY_URL` | 代理地址 | `http://127.0.0.1:7890` |
| `DEBUG_REQUEST` | 调试模式，记录完整请求/响应 | `false` |

### 直接运行

```bash
export CURSOR_TOKEN="your-token-here"
make run
```

### Docker

```bash
docker build -t cursor2api .
docker run -d -p 3010:3010 -e CURSOR_TOKEN="your-token-here" cursor2api
```

## 使用示例

```bash
# OpenAI 格式
curl http://localhost:3010/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer your-token" \
  -d '{
    "model": "claude-3.5-sonnet",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": true
  }'

# Anthropic 格式
curl http://localhost:3010/v1/messages \
  -H "Content-Type: application/json" \
  -H "x-api-key: your-token" \
  -d '{
    "model": "claude-3.5-sonnet",
    "max_tokens": 1024,
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": true
  }'
```

## 获取 Token

使用内置的登录工具获取 `WorkosCursorSessionToken`：

```bash
go run ./cmd/cursor2api login
```

按提示在浏览器中完成登录，token 会自动获取并输出。

## License

[MIT](LICENSE)
