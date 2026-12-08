FROM golang:1.26.10-alpine AS builder
RUN apk add --no-cache gcc musl-dev librdkafka-dev

WORKDIR /app
COPY . .

ENV CGO_ENABLED=1
RUN CGO_ENABLED=1 CGO_LDFLAGS="-lsasl2" go build -mod=vendor -tags musl -o picker-service .
FROM alpine:latest
RUN apk add --no-cache librdkafka
WORKDIR /app
COPY --from=builder /app/picker-service .
EXPOSE 8002
CMD ["./picker-service"]