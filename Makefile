# Bankshot build, test and homelab deploy. See README.md.

PLATFORMS := linux/amd64 darwin/arm64 darwin/amd64 windows/amd64
BUILD     := CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"
BINS      := $(foreach p,$(PLATFORMS),dist/bankshot-$(subst /,-,$(p))$(if $(findstring windows,$(p)),.exe))

# Assigned team-number prefix for submitted files, e.g. make zip TEAM=Team07_
TEAM ?=
ZIP  := dist/$(TEAM)bankshot-code.zip
# Folder (or files) for make summary
LOGS ?= logs/homelab

.PHONY: help test dist zip summary homelab homelab-status homelab-logs homelab-fetch homelab-uninstall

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

# The ZIP holds what is committed (git archive HEAD) plus the release binaries,
# so a stray local edit can never end up in the submission.
zip: dist
	@[ -n "$(TEAM)" ] || echo "note: no TEAM prefix; use make zip TEAM=<assigned prefix>"
	@[ -z "$$(git status --porcelain)" ] || echo "warning: uncommitted changes are NOT in the ZIP (it packages HEAD)"
	git archive --format=zip -o $(ZIP) --prefix=bankshot/dist/ $(addprefix --add-file=,$(BINS)) --prefix=bankshot/ HEAD
	@echo "wrote $(ZIP)"

summary:
	@go run ./cmd/summarize $(LOGS)

homelab:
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
