.PHONY: build demo test check

build:
	go build -trimpath -o probegrid .

demo:
	go run . -demo

test:
	go test -race ./...

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	$(MAKE) test
