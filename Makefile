.PHONY: build run test fmt vet clean docker-build docker-run

build:
	go build -o bin/patrolstation ./cmd/server

run:
	go run ./cmd/server

test:
	go test -timeout=120s -count=1 ./...

fmt:
	go fmt ./...

vet:
	go vet ./...

clean:
	rm -rf bin/

docker-build:
	docker build -t patrolstation .

docker-run:
	docker run -p 58986:58986 patrolstation
