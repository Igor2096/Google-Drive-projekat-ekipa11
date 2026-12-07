FROM golang:1.27-alpine AS build
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o users .

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache ca-certificates wget
COPY --from=build /app/users .
# HTTPS port Users servisa u Docker mrezi.
EXPOSE 8443
CMD ["./users"]
