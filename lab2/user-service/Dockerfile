FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY . .
RUN CGO_ENABLED=0 go build -mod=vendor -o user-service .


FROM alpine:latest
WORKDIR /app
COPY --from=builder /app/user-service .
EXPOSE 8001
CMD ["./user-service"]