# Management server image. Build context is the repo root (the server loads
# protocol/schemas at startup):
#   docker buildx build -f backend/server/Dockerfile --platform linux/amd64,linux/arm64 .
# Both stages run on the target platform: better-sqlite3 is a native module.

FROM node:24-slim AS build
# better-sqlite3 has no prebuilt binary for this Node ABI: compile it.
RUN apt-get update && apt-get install -y --no-install-recommends python3 make g++ \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app/backend/server
COPY backend/server/package.json backend/server/package-lock.json ./
RUN npm ci
COPY backend/server/tsconfig.json ./
COPY backend/server/src ./src
RUN npx tsc -p tsconfig.json && npm prune --omit=dev

FROM node:24-slim
ENV NODE_ENV=production \
    PORT=8080 \
    SQLITE_PATH=/data/lcdcr.sqlite \
    PROTOCOL_SCHEMAS_DIR=/app/protocol/schemas
WORKDIR /app/backend/server
COPY --from=build /app/backend/server/node_modules ./node_modules
COPY --from=build /app/backend/server/dist ./dist
COPY backend/server/package.json ./
COPY protocol/schemas /app/protocol/schemas
RUN mkdir -p /data && chown node:node /data
USER node
VOLUME /data
EXPOSE 8080 1883
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s \
  CMD node -e "fetch('http://127.0.0.1:8080/api/v1/health').then(r=>process.exit(r.ok?0:1),()=>process.exit(1))"
CMD ["node", "dist/src/main.js"]
