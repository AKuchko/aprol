LINT := bin/golangci-lint
LINT_VERSION := v2.8.0

.PHONY: fmt lint

$(LINT): Makefile
	GOBIN="$(CURDIR)/bin" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION)

fmt: $(LINT)
	$(LINT) fmt ./...

lint: $(LINT)
	$(LINT) run ./...
