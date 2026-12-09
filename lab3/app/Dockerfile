FROM golang:1.25-alpine AS builder
WORKDIR /app

COPY . .
RUN CGO_ENABLED=0 go build -mod=vendor -o app .

FROM alpine:latest
WORKDIR /app
COPY --from=builder /app/app .
EXPOSE 8082
CMD ["./app"]