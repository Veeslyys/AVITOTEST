FROM golang:1.26 AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /bin/api ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /bin/seed ./cmd/seed

FROM debian:bookworm-slim

WORKDIR /app

COPY --from=builder /bin/api /usr/local/bin/api
COPY --from=builder /bin/seed /usr/local/bin/seed
COPY migrations ./migrations

EXPOSE 8080

CMD ["api"]
