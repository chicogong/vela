.PHONY: proto build test run clean docker

# ---- Protobuf ----
proto:
	buf generate protocol/

# ---- Go ----
build:
	cd implementations/go && go build -o ../../bin/vela ./cmd/vela

test:
	cd implementations/go && go test ./...

run:
	cd implementations/go && go run ./cmd/vela

tidy:
	cd implementations/go && go mod tidy

# ---- Docker ----
docker:
	docker compose -f docker/docker-compose.yml up -d

docker-down:
	docker compose -f docker/docker-compose.yml down

# ---- Clean ----
clean:
	rm -rf bin/
	docker compose -f docker/docker-compose.yml down -v
