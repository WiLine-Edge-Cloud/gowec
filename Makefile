VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test test-integration test-open-issues smoke vet lint dist clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/gowec ./cmd/gowec

test:
	go test ./...

# The gowec binary against a fake API, one test per GitHub issue it fixed
# (test/integration). GOWEC_BIN=<path> tests another binary, such as a release.
test-integration:
	go test -tags integration -count=1 ./test/integration/

# The same, plus the checks for what open issues still ask; these fail, with
# what gowec did instead, until the issues are fixed.
test-open-issues:
	GOWEC_OPEN_ISSUES=1 go test -tags integration -count=1 ./test/integration/

# Read-only commands against a real API: GOWEC_SMOKE_CONTEXT=<saved context> make smoke
smoke:
	go test -tags smoke -count=1 -v ./test/smoke/

vet:
	go vet ./...

# What CI's lint job checks: formatting, a tidy go.mod, vet and staticcheck.
lint:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	go mod tidy -diff
	go vet -tags integration,smoke ./...
	GOOS=darwin go vet -tags integration,smoke ./test/...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 -tags integration,smoke ./...

# A release build of every platform into dist/, the way CI makes it
# (.goreleaser.yaml); publishes nothing.
dist:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist
