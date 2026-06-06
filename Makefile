.PHONY: build install test race vet lint fmt tidy check clean

build:
	go build -o subsnag .

install:
	go install .

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run

fmt:
	gofmt -w .

tidy:
	go mod tidy

# check runs the full pre-commit suite (mirrors CI).
check: race vet lint
	go build ./...

clean:
	rm -f subsnag
