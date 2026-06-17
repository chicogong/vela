FROM golang:1.25-alpine AS builder
WORKDIR /app
RUN apk add --no-cache gcc musl-dev
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=1 go build -o /vela ./cmd/vela

FROM alpine:3.19
RUN apk add --no-cache ca-certificates
COPY --from=builder /vela /usr/local/bin/vela
EXPOSE 8080
ENTRYPOINT ["vela"]
