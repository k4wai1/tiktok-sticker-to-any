BINARY := ttsticker
LDFLAGS := -s -w

.PHONY: build test race bench vet fmt clean check

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/ttsticker

test:
	go test ./...

race:
	go test -v -race ./...

bench:
	go test -run '^$$' -bench . -benchmem ./pkg/extractor

vet:
	go vet ./...

fmt:
	gofmt -w ./cmd ./pkg

check: vet race build

clean:
	rm -f $(BINARY)
