.PHONY: proto build test run clean docker cross-build tidy

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%d)

LDFLAGS = -X main.version=$(VERSION) \
          -X main.commit=$(COMMIT) \
          -X main.date=$(DATE)

# ---- Protobuf ----
proto:
	buf generate protocol/

# ---- Go ----
build:
	cd implementations/go && go build -ldflags "$(LDFLAGS)" -o ../../bin/vela ./cmd/vela

test:
	cd implementations/go && go test ./...

run:
	cd implementations/go && go run ./cmd/vela

tidy:
	cd implementations/go && go mod tidy

# ---- Cross-build ----
cross-build:
	@mkdir -p bin/
	cd implementations/go && GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../../bin/vela-linux-amd64 ./cmd/vela
	cd implementations/go && GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o ../../bin/vela-darwin-arm64 ./cmd/vela
	cd implementations/go && GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../../bin/vela-darwin-amd64 ./cmd/vela
	cd implementations/go && GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o ../../bin/vela-windows-amd64.exe ./cmd/vela

# ---- Docker ----
docker:
	docker compose -f docker/docker-compose.yml up -d

docker-down:
	docker compose -f docker/docker-compose.yml down

# ---- Clean ----
clean:
	rm -rf bin/
	docker compose -f docker/docker-compose.yml down -v
