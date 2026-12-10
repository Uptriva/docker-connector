FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /docker-connector ./cmd/connector

FROM alpine:3.21

RUN adduser -D -u 1000 connector
USER connector

COPY --from=builder /docker-connector /usr/local/bin/docker-connector

EXPOSE 9100

ENTRYPOINT ["docker-connector"]
CMD ["-config", "/etc/docker-connector/config.yaml"]
