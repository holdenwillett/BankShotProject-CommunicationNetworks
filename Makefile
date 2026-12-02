# Bankshot build, test and homelab deploy. See README.md.

PLATFORMS := linux/amd64 darwin/arm64 darwin/amd64 windows/amd64
BUILD     := CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"
BINS      := $(foreach p,$(PLATFORMS),dist/bankshot-$(subst /,-,$(p))$(if $(findstring windows,$(p)),.exe))

# Assigned team-number prefix for submitted files, e.g. make zip TEAM=Team07_
TEAM ?=
ZIP  := dist/$(TEAM)bankshot-code.zip
# Folder (or files) for make summary
LOGS ?= logs/homelab

.PHONY: help test dist zip zip-check summary homelab homelab-status homelab-logs homelab-fetch homelab-uninstall

help:
	@echo "make test               go vet + go test -race"
	@echo "make dist               binaries for Linux, macOS (arm64, amd64) and Windows in dist/"
	@echo "make zip TEAM=Team07_   committed source + binaries in dist/<TEAM>bankshot-code.zip"
	@echo "make summary            results tables from logs/homelab (LOGS=... for another folder)"
	@echo "make homelab            build for the Mac mini and (re)start it there on :8090"
	@echo "make homelab-status     agent state, port owner, last log lines"
	@echo "make homelab-logs       tail the homelab server log"
	@echo "make homelab-fetch      copy the homelab's run CSVs to logs/homelab/"
	@echo "make homelab-uninstall  stop the agent and remove its LaunchAgents plist"

test:
	go vet ./...
	go test -race ./...

dist:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=dist/bankshot-$$os-$$arch$$ext; \
		echo "build $$out"; \
		GOOS=$$os GOARCH=$$arch $(BUILD) -o $$out . || exit 1; \
	done

# The ZIP holds what is committed (git archive HEAD) plus binaries built from the
# working tree. They only match when the tree is clean, so zip refuses a dirty
# tree (zip-check runs before dist). FORCE=1 overrides that for a test build.
zip: zip-check dist
	@[ -n "$(TEAM)" ] || echo "note: no TEAM prefix; use make zip TEAM=<assigned prefix>"
	git archive --format=zip -o $(ZIP) --prefix=bankshot/dist/ $(addprefix --add-file=,$(BINS)) --prefix=bankshot/ HEAD
	@echo "wrote $(ZIP)"

zip-check:
	@if [ -n "$$(git status --porcelain)" ]; then \
		if [ "$(FORCE)" = 1 ]; then \
			echo "warning: FORCE=1 with uncommitted changes: the binaries include them, the source in the ZIP does not"; \
		else \
			echo "refusing to zip: uncommitted changes would be in the binaries but not in the source."; \
			echo "commit or stash them first (git status), or use FORCE=1 for a throwaway test build."; \
			exit 1; \
		fi; \
	fi

summary:
	@go run ./cmd/summarize $(LOGS)

# Tests run first so a broken build never reaches the Mac mini.
homelab: test
	@mkdir -p dist
	GOOS=darwin GOARCH=arm64 $(BUILD) -o dist/bankshot-darwin-arm64 .
	deploy/homelab.sh install dist/bankshot-darwin-arm64

homelab-status:
	@deploy/homelab.sh status

homelab-logs:
	@deploy/homelab.sh logs

homelab-fetch:
	@deploy/homelab.sh fetch

homelab-uninstall:
	@deploy/homelab.sh uninstall
