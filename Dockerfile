FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /vela ./cmd/vela

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /vela /usr/local/bin/vela
EXPOSE 50051 8080
ENTRYPOINT ["vela"]
