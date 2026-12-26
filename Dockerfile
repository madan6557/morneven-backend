# syntax=docker/dockerfile:1.7
FROM node:24-alpine AS builder

WORKDIR /app
RUN apk add --no-cache openssl

COPY package.json package-lock.json ./
COPY prisma ./prisma
COPY prisma.config.ts ./
RUN npm ci --no-audit --no-fund

COPY tsconfig.json ./
COPY src ./src
RUN npm run build \
  && npm prune --omit=dev \
  && rm -rf node_modules/typescript node_modules/@types

FROM node:24-alpine AS runtime

WORKDIR /app
RUN apk add --no-cache openssl ca-certificates tzdata \
  && mkdir -p /app/storage \
  && chown -R node:node /app

ENV NODE_ENV=production
ENV HOST=0.0.0.0
ENV PORT=8080
ENV NODE_OPTIONS="--max-old-space-size=384"
# HIVE containers reach the internet only through HTTPS_PROXY, which fetch() ignores without this.
ENV NODE_USE_ENV_PROXY=1

COPY --from=builder --chown=node:node /app/package.json ./package.json
COPY --from=builder --chown=node:node /app/prisma ./prisma
COPY --from=builder --chown=node:node /app/prisma.config.ts ./prisma.config.ts
COPY --from=builder --chown=node:node /app/node_modules ./node_modules
COPY --from=builder --chown=node:node /app/dist ./dist
COPY --from=builder --chown=node:node /app/src/seeds ./src/seeds

USER node
EXPOSE 8080

# HIVE sets http_proxy, and BusyBox wget would send this local check through it.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -Y off -qO- "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1 || exit 1

CMD ["sh", "-c", "npx --no-install prisma migrate deploy && exec node dist/src/server.js"]
