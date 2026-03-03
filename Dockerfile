FROM golang:1.23-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /cursor2api ./cmd/cursor2api

FROM alpine:3.20
RUN apk add --no-cache ca-certificates ripgrep
COPY --from=builder /cursor2api /usr/local/bin/cursor2api

EXPOSE 3010
ENTRYPOINT ["cursor2api"]
