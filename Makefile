.PHONY: test vet build check app build-macos zip

test:
	CGO_ENABLED=0 go test -count=1 ./...

vet:
	CGO_ENABLED=0 go vet ./...

build:
	CGO_ENABLED=0 go build ./...

check:
	CGO_ENABLED=0 go run ./cmd/koku-check

app:
	bash ./scripts/build-macos.sh

build-macos: app

zip:
	PACKAGE_ARCHIVE=1 bash ./scripts/build-macos.sh
