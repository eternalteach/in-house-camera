# Build from the top folder of the repository:
#   docker build -f server/Dockerfile -t in-house-camera:prototype .
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/server/internal/webui/dist ./internal/webui/dist
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /camserver ./cmd/camserver

# Nothing but the program: no shell and no package manager.
FROM scratch
COPY --from=server /camserver /usr/local/bin/camserver
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/camserver"]
