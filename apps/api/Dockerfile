FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api \
    && CGO_ENABLED=0 GOOS=linux go build -o /out/worker ./cmd/worker

FROM alpine:3.21 AS worker
RUN apk add --no-cache ca-certificates \
    && addgroup -S qafia \
    && adduser -S -G qafia qafia
WORKDIR /app
COPY --from=builder --chown=qafia:qafia /out/worker /app/worker
USER qafia
ENTRYPOINT ["/app/worker"]

FROM alpine:3.21 AS api
RUN apk add --no-cache ca-certificates \
    && addgroup -S qafia \
    && adduser -S -G qafia qafia
WORKDIR /app
COPY --from=builder --chown=qafia:qafia /out/api /app/api
USER qafia
EXPOSE 8080
ENTRYPOINT ["/app/api"]
