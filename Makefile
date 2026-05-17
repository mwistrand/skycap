.PHONY: build install build-portable test test-portable release release-portable clean

# Default targets build with SQLCipher support (encryption at rest).
# Requires CGO. Use the *-portable variants for pure-Go, no-CGO builds.

build:
	CGO_ENABLED=1 go build -tags sqlcipher -o bin/skycap ./cmd/skycap

install:
	CGO_ENABLED=1 go install -tags sqlcipher ./cmd/skycap

build-portable:
	CGO_ENABLED=0 go build -o bin/skycap ./cmd/skycap

test:
	CGO_ENABLED=1 go test -tags sqlcipher ./...

test-portable:
	CGO_ENABLED=0 go test ./...

# Cross-compile release. CGO + cross-compile requires per-target toolchains
# (Zig, xgo, or platform-native runners) which is out of scope here.
# `release` produces a SQLCipher build for the host platform only;
# `release-portable` produces pure-Go binaries for every target.
release:
	CGO_ENABLED=1 go build -tags sqlcipher -o dist/skycap ./cmd/skycap

release-portable:
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -o dist/skycap-darwin-arm64      ./cmd/skycap
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -o dist/skycap-darwin-amd64      ./cmd/skycap
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o dist/skycap-linux-amd64       ./cmd/skycap
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/skycap-windows-amd64.exe ./cmd/skycap

clean:
	rm -rf bin/ dist/
