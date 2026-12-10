# Local entry points for the kos-storage extension package. CI runs `lint`,
# `test`, `contract`, `acceptance`, `cover` and `package`, one step per target;
# nothing here pushes or publishes: the repository is the delivery.

SHELL := /bin/sh
GO ?= go

# COVERAGE_MIN is the statement rate the unit suite must reach. COVERAGE_FILE is
# the profile the gate reads; cover-check judges any existing profile, so a
# baseline profile from another checkout is applied to the same gate.
# COVER_PACKAGES is the package set the unit suites run, in go test's
# space-separated form; COVER_PATTERNS is the same set in -coverpkg's
# comma-separated form, so both name every production package.
COVERAGE_MIN ?= 80
COVERAGE_FILE ?= coverage.out
COVER_PACKAGES ?= ./pkg/... ./cmd/...
COVER_PATTERNS ?= ./pkg/...,./cmd/...

# SHA512SUM names the digest command the envtest unpack verifies with. A host
# without coreutils' sha512sum passes SHA512SUM='shasum -a 512'.
SHA512SUM ?= sha512sum

# The retained acceptance cases judge kernel controllers on a real API server:
# the envtest release below supplies kube-apiserver and etcd. The pinned version
# is written here only; CI reads it for the cache key.
ENVTEST_K8S_VERSION ?= 1.37.0
ENVTEST_ASSETS ?= $(CURDIR)/bin/envtest
ENVTEST_ARCHIVE := envtest-v$(ENVTEST_K8S_VERSION)-$(shell $(GO) env GOOS)-$(shell $(GO) env GOARCH).tar.gz
ENVTEST_URL := https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v$(ENVTEST_K8S_VERSION)/$(ENVTEST_ARCHIVE)
ENVTEST_STAMP := $(ENVTEST_ASSETS)/.version

.PHONY: all build verify fmt-check vet lint test contract acceptance cover cover-check package clean envtest-version envtest-assets

all: verify test

build:
	$(GO) build ./...

verify: fmt-check vet

# fmt-check fails on any file gofmt would rewrite, so a stale format cannot hide
# behind a passing test run.
fmt-check:
	@unformatted=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt required for:"; echo "$$unformatted"; exit 1; \
	fi

vet:
	$(GO) vet ./...

lint: verify

test:
	$(GO) test $(COVER_PACKAGES) -count=1

# acceptance runs the retained acceptance cases over the pinned envtest release.
# They cover the criteria kosd does not assert yet; `test` stays unit-only, so
# these packages never enter the coverage denominator.
acceptance: envtest-assets
	KUBEBUILDER_ASSETS="$(ENVTEST_ASSETS)" $(GO) test ./tests/acceptance/... -count=1 -v

# contract drives the declaration document this repository builds through the
# kernel's in-process install evaluation; it is not part of the unit coverage
# rate, because it judges the artifact, not the product's rules.
contract:
	$(GO) test ./tests/contract -count=1 -v

# cover runs the unit suites and applies the coverage gate to their profile.
# cover-check judges any existing profile with the same threshold and the same
# zero-statement guard, so the baseline profile of another checkout is applied
# to the identical gate.
cover:
	$(GO) test $(COVER_PACKAGES) -count=1 -covermode=count -coverpkg=$(COVER_PATTERNS) \
		-coverprofile=$(COVERAGE_FILE)
	@$(MAKE) --no-print-directory cover-check

# cover-check fails when the combined statement rate of the production packages
# is below COVERAGE_MIN. -coverpkg covers every listed package, so a package
# without a test file still counts its statements at zero instead of dropping
# out of the denominator; the guard fails the target when a listed package
# contributes no block to the profile at all. The comparison happens on the raw
# counts, so a value rounding up to the threshold cannot pass.
cover-check:
	@test -f $(COVERAGE_FILE) || { echo "missing coverage profile $(COVERAGE_FILE)"; exit 1; }
	@unmeasured=""; \
	for pkg in $$($(GO) list -f '{{.ImportPath}}' $(COVER_PACKAGES)); do \
		grep -q "^$$pkg/" $(COVERAGE_FILE) || unmeasured="$$unmeasured $$pkg"; \
	done; \
	if [ -n "$$unmeasured" ]; then \
		echo "production packages with no measured statements:$$unmeasured"; exit 1; \
	fi
	@awk -v min=$(COVERAGE_MIN) 'NR > 1 { \
			key = $$1; statements[key] = $$2; \
			if (!(key in seen) || $$3 > hits[key]) { hits[key] = $$3; seen[key] = 1 } \
		} END { \
			for (key in seen) { total += statements[key]; if (hits[key] > 0) covered += statements[key] } \
			pct = (total ? 100 * covered / total : 0); \
			printf "coverage: %d/%d statements = %.2f%% (threshold %s%%)\n", covered, total, pct, min; \
			if (!(total > 0 && pct >= min)) { print "coverage below " min "%"; exit 1 } \
		}' $(COVERAGE_FILE)


# package builds the extension artifact through the SDK's packing path; the
# command prints the package digest and, with -install-doc, the install digest.
package:
	$(GO) run ./cmd/kos-storage-package -out dist

clean:
	$(GO) clean -testcache
	rm -rf dist

envtest-version:
	@echo $(ENVTEST_K8S_VERSION)

# envtest-assets unpacks the pinned control plane only after the published
# sha512 matches; the stamp is written last, so a failed unpack re-downloads.
envtest-assets:
	@set -e; \
	has_binaries() { \
		for b in kube-apiserver etcd; do [ -x "$(ENVTEST_ASSETS)/$$b" ] || return 1; done; \
	}; \
	if [ "$$(cat "$(ENVTEST_STAMP)" 2>/dev/null)" = "$(ENVTEST_K8S_VERSION)" ] && has_binaries; then \
		exit 0; \
	fi; \
	echo "downloading $(ENVTEST_URL)"; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	curl -fsSL "$(ENVTEST_URL)" -o "$$tmp/$(ENVTEST_ARCHIVE)"; \
	curl -fsSL "$(ENVTEST_URL).sha512" -o "$$tmp/$(ENVTEST_ARCHIVE).sha512"; \
	want=$$(cut -d' ' -f1 "$$tmp/$(ENVTEST_ARCHIVE).sha512"); \
	got=$$($(SHA512SUM) "$$tmp/$(ENVTEST_ARCHIVE)" | cut -d' ' -f1); \
	if [ -z "$$want" ] || [ "$$want" != "$$got" ]; then \
		echo "sha512 mismatch for $(ENVTEST_ARCHIVE)" >&2; exit 1; \
	fi; \
	rm -rf "$(ENVTEST_ASSETS)"; \
	mkdir -p "$(ENVTEST_ASSETS)"; \
	tar -xzf "$$tmp/$(ENVTEST_ARCHIVE)" -C "$(ENVTEST_ASSETS)" --strip-components=2 "controller-tools/envtest"; \
	has_binaries || { echo "the envtest release lacks kube-apiserver or etcd" >&2; exit 1; }; \
	echo "$(ENVTEST_K8S_VERSION)" > "$(ENVTEST_STAMP)"
