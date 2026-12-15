# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /src
COPY api/openapi.yaml ./api/openapi.yaml
COPY frontend/package*.json ./frontend/
WORKDIR /src/frontend
RUN npm ci
COPY frontend/ ./
RUN npm run gen:types && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS backend-builder
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=0.1.0-dev
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend-builder /src/frontend/dist/ ./web/dist/
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/kugada ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
USER 65532:65532
COPY --from=backend-builder /out/kugada /usr/local/bin/kugada
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/kugada"]
