# ---- build ----
FROM golang:1.24-alpine AS build
WORKDIR /app

# Prvo samo go.mod/go.sum da bi Docker kesirao preuzete zavisnosti.
# go.sum se generise sa `go mod tidy` - zato glob, da build radi i pre toga.
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /files-service ./cmd

# ---- run ----
FROM alpine:3.20
# wget sluzi za healthcheck preko HTTPS-a (docker-compose.yml).
# Folderi za stari sadrzaj (/data/files) i sertifikat (/certs) moraju da postoje
# u imidzu i da pripadaju appuser-u, jer Docker od njih preuzima vlasnistvo kada
# montira imenovani volume. Servis ne radi kao root.
RUN apk add --no-cache ca-certificates wget \
 && adduser -D -u 10001 appuser \
 && mkdir -p /data/files /certs \
 && chown -R appuser:appuser /data /certs
USER appuser
COPY --from=build /files-service /files-service
# HTTPS (T-51)
EXPOSE 8082
ENTRYPOINT ["/files-service"]
