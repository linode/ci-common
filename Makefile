## --------------------------------------------
## Build deps (that can't be installed by mise)
## --------------------------------------------

CACHE_BIN ?= $(CURDIR)/bin
LOCALBIN ?= $(CACHE_BIN)

NILAWAY              ?= $(LOCALBIN)/nilaway
GOLANGCI_LINT_CUSTOM ?= $(CACHE_BIN)/golangci-lint-custom

# renovate: datasource=go depName=go.uber.org/nilaway
NILAWAY_VERSION          ?= d2274102dc2eab9f77cef849a5470a6ebf983125

.PHONY: nilaway
nilaway: $(NILAWAY) ## Download nilaway locally if necessary.

$(NILAWAY): $(LOCALBIN)
	GOBIN=$(LOCALBIN) go install go.uber.org/nilaway/cmd/nilaway@$(NILAWAY_VERSION)

.PHONY: golangci-lint-custom
golangci-lint-custom: $(GOLANGCI_LINT_CUSTOM)
$(GOLANGCI_LINT_CUSTOM): # Build golangci-lint-custom from custom configuration.
	golangci-lint custom --version v$(shell mise current golangci-lint)

## --------------------------------------
## Development
## --------------------------------------

.PHONY: lint
lint: ## Run lint against code.
	golangci-lint run -c .golangci.yml

.PHONY: nilcheck
nilcheck: golangci-lint-custom ## Run nil check against code.
	$(GOLANGCI_LINT_CUSTOM) run -c .golangci-nilaway.yml

.PHONY: vulncheck
vulncheck: ## Run vulnerability check against code.
	govulncheck ./...
