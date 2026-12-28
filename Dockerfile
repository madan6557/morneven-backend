# syntax=docker/dockerfile:1.7
FROM golang:1.26-alpine AS builder

WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
ARG BUILD_VERSION=1.0.0-rc.1
ARG BUILD_COMMIT_SHA=""
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.buildVersion=${BUILD_VERSION} -X main.buildCommitSHA=${BUILD_COMMIT_SHA}" -o /out/morneven-backend ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/sync-canon ./cmd/sync-canon

FROM alpine:3.21 AS runtime

WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -S morneven && adduser -S -G morneven morneven \
 && mkdir -p /app/storage \
 && chown -R morneven:morneven /app

ENV NODE_ENV=production
ENV HOST=0.0.0.0
ENV PORT=8080
ENV GOMEMLIMIT=192MiB

COPY --from=builder --chown=morneven:morneven /out/morneven-backend /app/morneven-backend
COPY --from=builder --chown=morneven:morneven /out/sync-canon /app/sync-canon
COPY --chown=morneven:morneven prisma/migrations ./prisma/migrations
COPY --chown=morneven:morneven src/seeds ./src/seeds

USER morneven
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1 || exit 1

CMD ["/app/morneven-backend"]
