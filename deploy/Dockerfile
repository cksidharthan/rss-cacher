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

WORKDIR /app
COPY --from=builder /out/rss-cacher ./rss-cacher

# Create the data dir and hand it to the app user before switching to it and
# declaring the volume - otherwise Docker initializes the mount point as
# root:root and the non-root process can't create pb_data underneath it.
RUN mkdir -p /app/data/pb_data && chown -R rss-cacher:rss-cacher /app

USER rss-cacher

ENV POCKETBASE_DATA_DIR=/app/data/pb_data
VOLUME ["/app/data"]

EXPOSE 8080

ENTRYPOINT ["./rss-cacher"]
