# 1. UI Build (Läuft nativ auf der Host-Plattform des Macs für maximales Tempo)
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2. Go Backend Build (Cross-Compilation ohne QEMU-Emulation)
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS backend
WORKDIR /src

# Automatisch von Docker Buildx bereitgestellt:
ARG TARGETOS
ARG TARGETARCH

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/

# Cross-Compile direkt für die Zielarchitektur
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

# 3. Minimales Runtime-Image (Nimmt automatisch die Ziel-Architektur an)
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=backend /server /server
COPY --from=ui /src/web/dist /web/dist
ENV STATIC_DIR=/web/dist
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/server"]