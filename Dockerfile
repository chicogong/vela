FROM golang:1.22-alpine AS builder
WORKDIR /app
RUN apk add --no-cache gcc musl-dev
COPY implementations/go/go.mod implementations/go/go.sum ./
RUN go mod download
COPY implementations/go/ ./
RUN CGO_ENABLED=1 go build -o /vela ./cmd/vela

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /vela /usr/local/bin/vela
EXPOSE 50051 8080
ENTRYPOINT ["vela"]
