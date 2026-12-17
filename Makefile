VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test vet lint dist clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/gowec ./cmd/gowec

test:
	go test ./...

vet:
	go vet ./...

# What CI's lint job checks: formatting, a tidy go.mod, vet and staticcheck.
lint:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	go mod tidy -diff
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

# A release build of every platform into dist/, the way CI makes it
# (.goreleaser.yaml); publishes nothing.
dist:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist
