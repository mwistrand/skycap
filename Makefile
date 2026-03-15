.PHONY: build install test release clean

build:
	go build -o bin/skycap ./cmd/skycap

install:
	go install ./cmd/skycap

test:
	go test ./...

release:
	GOOS=darwin  GOARCH=arm64 go build -o dist/skycap-darwin-arm64      ./cmd/skycap
	GOOS=darwin  GOARCH=amd64 go build -o dist/skycap-darwin-amd64      ./cmd/skycap
	GOOS=linux   GOARCH=amd64 go build -o dist/skycap-linux-amd64       ./cmd/skycap
	GOOS=windows GOARCH=amd64 go build -o dist/skycap-windows-amd64.exe ./cmd/skycap

clean:
	rm -rf bin/ dist/
