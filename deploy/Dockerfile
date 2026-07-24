FROM node:22-alpine AS frontend-builder

WORKDIR /src/frontend

RUN corepack enable

COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile

COPY frontend/ ./
RUN pnpm run build

FROM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /src/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 go build -o /out/rss-cacher .

FROM alpine:3.20

RUN adduser -D -u 10001 rss-cacher
USER rss-cacher

WORKDIR /app
COPY --from=builder /out/rss-cacher ./rss-cacher

ENV POCKETBASE_DATA_DIR=/app/data/pb_data
VOLUME ["/app/data"]

EXPOSE 8080

ENTRYPOINT ["./rss-cacher"]
