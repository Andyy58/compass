# One gate for humans, agents, the pre-commit hook and CI: `make check` must pass before every commit.
.PHONY: check fmt test golden setup

check:
	@unformatted="$$(gofmt -l cmd internal)"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt: these files are not formatted:"; echo "$$unformatted"; \
		echo "    fix: run 'make fmt'."; exit 1; \
	fi
	go vet ./...
	go tool staticcheck ./...
	go test -race ./...

fmt:
	gofmt -w cmd internal

test:
	go test -race ./...

# Rewrites every package's golden files after an intended output change. Review the diff before committing.
golden:
	UPDATE_GOLDEN=1 go test ./internal/...

setup:
	git config core.hooksPath .githooks
	@echo "pre-commit hook installed: make check runs before every commit"
