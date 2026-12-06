
# ---- build ----
FROM golang:1.24-alpine AS build
WORKDIR /app

COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /files-service ./cmd

# ---- run ----
FROM alpine:3.20

RUN adduser -D -u 10001 appuser \
 && mkdir -p /data/files /certs \
 && chown -R appuser:appuser /data /certs

COPY --from=build /files-service /files-service

USER appuser

EXPOSE 8082
ENTRYPOINT ["/files-service"]
