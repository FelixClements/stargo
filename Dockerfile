# 1. Frontend. The generated API types are part of the source code.
FROM node:26.14.0-trixie-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# 2. One binary with the frontend inside.
FROM golang:1.27.5-trixie AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
# The cache makes the next build on the same computer much faster.
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app && mkdir /out/files

# 3. Only the binary: no shell, no package manager, not root.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=server /out/app /app
# A new volume gets the owner of this folder.
COPY --from=server --chown=nonroot:nonroot /out/files /files
# What a server needs to run this version: see scripts/deploy.sh.
COPY compose.yaml compose.own-proxy.yaml /server/
COPY deploy /server/deploy
COPY scripts/deploy.sh scripts/restore.sh /server/scripts/
ENV FILES_FOLDER=/files
EXPOSE 8080
ENTRYPOINT ["/app"]
CMD ["serve"]
