FROM golang:1.26-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /deepseek-proxy .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /deepseek-proxy /deepseek-proxy

EXPOSE 8080
CMD ["/deepseek-proxy"]
