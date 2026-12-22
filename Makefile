VERSION ?= 0.1.0-alpha.9
DIST    := dist
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all windows app-windows app-linux convert test vet clean

all: test windows

# Windows GUI executable, version in the file name.
windows:
	mkdir -p $(DIST)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
		-ldflags "$(LDFLAGS) -H=windowsgui" \
		-o $(DIST)/ptx-to-flp_v$(VERSION)_windows_amd64.exe ./cmd/ptx-to-flp

# The window for every system (Wails). macOS builds are made on a Mac (see .github/workflows).
app-windows:
	mkdir -p $(DIST)
	go run ./tools/mkres $(VERSION) app/rsrc_windows_amd64.syso manifest
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -tags desktop,production \
		-ldflags "$(LDFLAGS) -H windowsgui" -o $(DIST)/FLPTX-Windows.exe ./app

# The converter without a window, for every system.
convert:
	mkdir -p $(DIST)
	go run ./tools/mkres $(VERSION) cmd/flptx-convert/rsrc_windows_amd64.syso
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/FLPTX-Convert.exe ./cmd/flptx-convert
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/flptx-convert ./cmd/flptx-convert

app-linux:
	mkdir -p $(DIST)
	CGO_ENABLED=1 go build -trimpath -tags desktop,production,webkit2_41 \
		-ldflags "$(LDFLAGS)" -o $(DIST)/FLPTX ./app

test:
	go test ./...

vet:
	go vet ./...
	GOOS=windows go vet ./cmd/...

clean:
	rm -rf $(DIST)
