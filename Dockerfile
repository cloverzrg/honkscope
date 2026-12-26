FROM node:24-alpine AS frontend-deps
WORKDIR /src/dashboard
COPY dashboard/package*.json ./
RUN npm ci --no-audit --no-fund

FROM frontend-deps AS frontend
COPY dashboard/ ./
RUN npm run build

FROM golang:1.26-alpine AS deps
RUN apk add --no-cache ca-certificates gcc musl-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS mock-builder
COPY cmd/mockhonk ./cmd/mockhonk
COPY internal/honk ./internal/honk
COPY internal/store ./internal/store
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /mockhonk ./cmd/mockhonk

FROM alpine:3.24 AS mock
COPY --from=mock-builder /mockhonk /mockhonk
ENTRYPOINT ["/mockhonk"]

FROM deps AS builder
COPY cmd/server ./cmd/server
COPY internal ./internal
COPY --from=frontend /src/internal/dashboard/static/dist ./internal/dashboard/static/dist
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM alpine:3.24 AS runtime
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /server /app/server
ENV LISTEN_ADDR=:3070
EXPOSE 3070
HEALTHCHECK --interval=20s --timeout=4s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:3070/healthz || exit 1
ENTRYPOINT ["/app/server"]
