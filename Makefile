.PHONY: test typecheck build build-linux acceptance clean

test:
	go test ./...

typecheck:
	go test ./... -run '^$$'

build:
	go build -o dist/f2bui ./cmd/f2bui

build-linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/f2bui-linux-amd64 ./cmd/f2bui
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o dist/f2bui-linux-arm64 ./cmd/f2bui

acceptance:
	scripts/acceptance-matrix.sh

clean:
	rm -rf dist
