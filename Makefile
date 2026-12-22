.PHONY: build sign menu-app verify-signatures test cross clean linux-dist \
        pkg-only-root pkg-only pkg-only-signed pkg-only-notarised \
        pkg-full-root pkg-full pkg-full-signed pkg-full-notarised \
        pkg-dist pkg-dist-signed pkg-dist-notarised \
        pkg-dist-only pkg-dist-only-signed pkg-dist-only-notarised \
        verify-pkg-only verify-pkg-full \
        pkg-menu-root pkg-menu pkg-menu-signed pkg-menu-notarised \
        pkg-dist-menu pkg-dist-menu-signed pkg-dist-menu-notarised release-files

# Single source of truth for the binary version.
VERSION := 1.7.0
MENU_VERSION ?= $(VERSION)
LDFLAGS := -X main.version=$(VERSION)

BIN_DIR := bin
DIST_DIR := dist
# Intermediates (pkg roots, component pkgs, the menu .app, staging) live in
# dist/build; the channel mirror is dist/releases (latest.json at its root,
# each version's pkg in dist/releases/<version>/), old builds in dist/archive.
BUILD_DIR := $(DIST_DIR)/build
RELEASE_DIR := $(DIST_DIR)/releases

# Machine-local release settings (signing identities, notary profile,
# CS_REPO). Not tracked; see release.local.mk.example.
-include release.local.mk
export TAINER_SIGNING_IDENTITY TAINER_SIGNING_INSTALLER_IDENTITY TAINER_NOTARY_PROFILE CS_REPO

# Source of the *.tainer.me wildcard cert bundled into the installers. The
# first run copies it into ~/.config/tainer/certs so Caddy can serve
# browser-trusted HTTPS with no prompt. Override with TAINER_CERT_DIR=/abs/path.
TAINER_CERT_DIR ?= $(HOME)/.config/tainer/certs

# bundle-certs,<pkg-root> — drop the wildcard cert+key into a pkg staging
# root at opt/tainer/share/tainer/certs. The key ships in the pkg (mode 0644
# so the unprivileged first-run copy can read it); acceptable because
# *.tainer.me only ever resolves to loopback for local dev.
define bundle-certs
	@if [ ! -f "$(TAINER_CERT_DIR)/tainer.me.crt" ] || [ ! -f "$(TAINER_CERT_DIR)/tainer.me.key" ]; then \
		echo "pkg: missing tainer.me cert/key in $(TAINER_CERT_DIR) (set TAINER_CERT_DIR=/abs/path)" >&2; \
		exit 1; \
	fi
	mkdir -p $(1)/opt/tainer/share/tainer/certs
	install -m 0644 $(TAINER_CERT_DIR)/tainer.me.crt $(1)/opt/tainer/share/tainer/certs/
	install -m 0644 $(TAINER_CERT_DIR)/tainer.me.key $(1)/opt/tainer/share/tainer/certs/
endef

# Default target — builds the host CLI.
build: $(BIN_DIR)/tainer

# FORCE prerequisite so this always re-runs. Without it, make treats an
# existing bin/tainer as up-to-date (the target has no source prereqs) and
# skips go build — which silently ships a stale binary through sign/pkg.
# Go's build cache makes a no-op recompile near-instant.
$(BIN_DIR)/tainer: FORCE
	@mkdir -p $(BIN_DIR)
	go build -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/tainer ./cmd/tainer

FORCE:

test:
	go test ./...

# Cross-compilation gate: every supported GOOS/GOARCH must compile.
# Build-only (no artifacts kept): -o /dev/null works per-binary, but
# pkg/... is a compile check, so plain `go build`.
cross:
	GOOS=darwin GOARCH=arm64 go build ./cmd/tainer ./pkg/...
	GOOS=linux GOARCH=amd64 go build ./cmd/tainer ./pkg/...
	GOOS=linux GOARCH=arm64 go build ./cmd/tainer ./pkg/...
	GOOS=windows GOARCH=amd64 go build ./cmd/tainer ./pkg/...

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)

# ---------------------------------------------------------------------------
# Code signing for the tainer CLI. Matches cyberstack's pattern: real
# identity from $TAINER_SIGNING_IDENTITY when set, ad-hoc "-" otherwise.
# The CLI gets the same hardened-runtime treatment as cyberstackd so the
# notarisation chain stays consistent across both .pkgs.
# ---------------------------------------------------------------------------
SIGN_IDENTITY := $(if $(TAINER_SIGNING_IDENTITY),$(TAINER_SIGNING_IDENTITY),-)
SIGN_FLAGS_BASE := --force --options runtime --timestamp

# Fail fast when a signed package is requested without the signing identities.
# Without this, an unset TAINER_SIGNING_IDENTITY only warned and shipped
# ad-hoc binaries, which Apple's notary then rejects after a full upload.
.PHONY: require-sign-identity
require-sign-identity:
	@if [ "$(SIGN_IDENTITY)" = "-" ]; then \
		echo "set TAINER_SIGNING_IDENTITY — a signed package can't be built ad-hoc" >&2; exit 1; \
	fi
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
# Release preflight: the control image this build pins must exist on ghcr,
# otherwise a signed release ships a tainer whose control pod can't be pulled.
# CONTROL_IMAGE_VERSION_OVERRIDE swaps the version (for testing the failure).
CONTROL_IMAGE_VERSION := $(or $(CONTROL_IMAGE_VERSION_OVERRIDE),$(shell sed -n 's/^const controlImageVersion = "\(.*\)"/\1/p' pkg/tainer/pod/control.go))

.PHONY: preflight-control-image
preflight-control-image:
	@v="$(CONTROL_IMAGE_VERSION)"; \
	if [ -z "$$v" ]; then echo "can't read controlImageVersion from pkg/tainer/pod/control.go" >&2; exit 1; fi; \
	token=$$(curl -fsS --max-time 20 "https://ghcr.io/token?service=ghcr.io&scope=repository:cyber5-io/tainer-control:pull" 2>/dev/null | sed -n 's/.*"token":"\([^"]*\)".*/\1/p'); \
	if [ -z "$$token" ]; then echo "couldn't get a ghcr token (offline?)" >&2; exit 1; fi; \
	code=$$(curl -s -o /dev/null -w '%{http_code}' -I -H "Authorization: Bearer $$token" -H "Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json, application/vnd.docker.distribution.manifest.list.v2+json" "https://ghcr.io/v2/cyber5-io/tainer-control/manifests/$$v"); \
	case "$$code" in \
		200) ;; \
		404) echo "control image $$v is not published on ghcr — tag tainer-control v$$v first" >&2; exit 1 ;; \
		000) echo "couldn't reach ghcr" >&2; exit 1 ;; \
		401|403) echo "ghcr refused the request" >&2; exit 1 ;; \
		*) echo "unexpected ghcr response ($$code) checking control image $$v" >&2; exit 1 ;; \
	esac; \
	echo "control image $$v is published on ghcr"

ENT_DIR := packaging/entitlements

sign: build
	@if [ "$(SIGN_IDENTITY)" = "-" ]; then \
		echo "warning: TAINER_SIGNING_IDENTITY unset, ad-hoc signing (NOT notarisable)"; \
	fi
	codesign $(SIGN_FLAGS_BASE) --sign "$(SIGN_IDENTITY)" \
		--entitlements $(ENT_DIR)/tainer.entitlements.plist \
		$(BIN_DIR)/tainer

verify-signatures:
	@codesign --display --verbose=2 $(BIN_DIR)/tainer 2>&1 | \
		grep -E '^(Identifier|Authority|TeamIdentifier|Format)' || true
	@codesign --verify --strict --verbose=2 $(BIN_DIR)/tainer 2>&1 | tail -3

# ---------------------------------------------------------------------------
# tainer-only.pkg — minimal installer.
#
# Just installs the tainer CLI at /opt/tainer/bin/tainer and symlinks
# /usr/local/bin/tainer to it. For users who already have cyberstack
# installed via cyberstack.pkg.
# ---------------------------------------------------------------------------
PKG_ONLY_ROOT     := $(BUILD_DIR)/pkg-only-root
PKG_ONLY_SCRIPTS  := $(BUILD_DIR)/pkg-only-scripts
PKG_ONLY_NAME     := tainer-only-$(VERSION).pkg
PKG_ONLY_OUT      := $(BUILD_DIR)/$(PKG_ONLY_NAME)
PKG_ONLY_IDENTIFIER := io.cyber5.tainer.only

pkg-only-root: sign
	rm -rf $(PKG_ONLY_ROOT) $(PKG_ONLY_SCRIPTS)
	mkdir -p $(PKG_ONLY_ROOT)/opt/tainer/bin
	mkdir -p $(PKG_ONLY_SCRIPTS)
	install -m 0755 $(BIN_DIR)/tainer $(PKG_ONLY_ROOT)/opt/tainer/bin/
	$(call bundle-certs,$(PKG_ONLY_ROOT))
	install -m 0755 packaging/scripts/postinstall-only $(PKG_ONLY_SCRIPTS)/postinstall
	@echo "pkg-only-root assembled at $(PKG_ONLY_ROOT)"

pkg-only: pkg-only-root
	mkdir -p $(BUILD_DIR)
	pkgbuild \
		--root $(PKG_ONLY_ROOT) \
		--scripts $(PKG_ONLY_SCRIPTS) \
		--identifier $(PKG_ONLY_IDENTIFIER) \
		--version $(VERSION) \
		--install-location / \
		$(PKG_ONLY_OUT)
	@echo "Built $(PKG_ONLY_OUT) (unsigned)"

# Distinct env var from the application identity — Apple issues two
# separate Developer ID certificates per team. productsign needs the
# Installer one; codesign uses the Application one.
INSTALLER_SIGN_IDENTITY := $(TAINER_SIGNING_INSTALLER_IDENTITY)
NOTARY_PROFILE := $(if $(TAINER_NOTARY_PROFILE),$(TAINER_NOTARY_PROFILE),tainer-notarize)

pkg-only-signed: require-sign-identity preflight-control-image pkg-only
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_ONLY_OUT) $(PKG_ONLY_OUT).signed
	mv $(PKG_ONLY_OUT).signed $(PKG_ONLY_OUT)

pkg-only-notarised: pkg-only-signed
	xcrun notarytool submit $(PKG_ONLY_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_ONLY_OUT)

# ---------------------------------------------------------------------------
# Distribution wrapper — the brandable installer.
#
# pkgbuild output is a bare component package: Installer.app shows the
# generic grey flow for it, no branding hooks at all. productbuild
# wraps a component in a distribution archive whose Distribution XML
# carries the brand surface: background image (light + dark),
# welcome/conclusion HTML panes, window title. Assets live in
# packaging/installer/resources; the XML template has @VERSION@ and
# @COMPONENT_PKG@ stamped at wrap time.
#
# pkg-dist wraps the FULL starter pack (tainer.pkg). Preview without
# signing: `make pkg-dist` then open dist/tainer-dist-$(VERSION).pkg.
# ---------------------------------------------------------------------------
PKG_DIST_NAME := tainer-dist-$(VERSION).pkg
PKG_DIST_OUT  := $(BUILD_DIR)/$(PKG_DIST_NAME)
PKG_DIST_ONLY_NAME := tainer-only-dist-$(VERSION).pkg
PKG_DIST_ONLY_OUT  := $(BUILD_DIR)/$(PKG_DIST_ONLY_NAME)

pkg-dist: pkg-full
	sed -e 's/@VERSION@/$(VERSION)/' -e 's/@COMPONENT_PKG@/$(PKG_FULL_NAME)/' \
		packaging/installer/distribution.xml > $(BUILD_DIR)/distribution.xml
	productbuild \
		--distribution $(BUILD_DIR)/distribution.xml \
		--resources packaging/installer/resources \
		--package-path $(BUILD_DIR) \
		$(PKG_DIST_OUT)
	@echo "Built $(PKG_DIST_OUT) (unsigned distribution pkg)"

pkg-dist-only: pkg-only
	sed -e 's/@VERSION@/$(VERSION)/' -e 's/@COMPONENT_PKG@/$(PKG_ONLY_NAME)/' \
		-e 's/io.cyber5.tainer"/io.cyber5.tainer.only"/g' \
		-e 's/id="io.cyber5.tainer"/id="io.cyber5.tainer.only"/g' \
		packaging/installer/distribution.xml > $(BUILD_DIR)/distribution-only.xml
	productbuild \
		--distribution $(BUILD_DIR)/distribution-only.xml \
		--resources packaging/installer/resources \
		--package-path $(BUILD_DIR) \
		$(PKG_DIST_ONLY_OUT)
	@echo "Built $(PKG_DIST_ONLY_OUT) (unsigned distribution pkg)"

pkg-dist-only-signed: require-sign-identity preflight-control-image pkg-dist-only
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_DIST_ONLY_OUT) $(PKG_DIST_ONLY_OUT).signed
	mv $(PKG_DIST_ONLY_OUT).signed $(PKG_DIST_ONLY_OUT)

pkg-dist-only-notarised: pkg-dist-only-signed
	xcrun notarytool submit $(PKG_DIST_ONLY_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_DIST_ONLY_OUT)

pkg-dist-signed: require-sign-identity preflight-control-image pkg-dist
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_DIST_OUT) $(PKG_DIST_OUT).signed
	mv $(PKG_DIST_OUT).signed $(PKG_DIST_OUT)

pkg-dist-notarised: pkg-dist-signed
	xcrun notarytool submit $(PKG_DIST_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_DIST_OUT)

verify-pkg-only:
	@pkgutil --check-signature $(PKG_ONLY_OUT) || true
	@echo
	@spctl --assess --type install --verbose=2 $(PKG_ONLY_OUT) 2>&1 || true
	@echo
	@pkgutil --payload-files $(PKG_ONLY_OUT)

# ---------------------------------------------------------------------------
# tainer.pkg — starter pack.
#
# Embeds everything cyberstack.pkg ships PLUS the tainer CLI and a
# combined postinstall. The cyberstack pkg-root tree is pulled from a
# sibling checkout of the cyber-stack repo (override the path with
# $CYBERSTACK_REPO if your layout differs).
#
# Why we don't make this a multi-component .pkg: a single component
# keeps Installer.app's UI to one click. A user who wants "cyberstack
# only" installs cyberstack.pkg directly from the cyber-stack repo.
# ---------------------------------------------------------------------------
CYBERSTACK_REPO  := $(if $(CS_REPO),$(CS_REPO),../cyber-stack)
PKG_FULL_ROOT    := $(BUILD_DIR)/pkg-full-root
PKG_FULL_SCRIPTS := $(BUILD_DIR)/pkg-full-scripts
PKG_FULL_NAME    := tainer-$(VERSION).pkg
PKG_FULL_OUT     := $(BUILD_DIR)/$(PKG_FULL_NAME)
PKG_FULL_IDENTIFIER := io.cyber5.tainer

# ---------------------------------------------------------------------------
# Tainer Menu — the menu-bar app bundle (LSUIElement agent). Built into
# an .app so the installer can drop it in /Applications; the app registers
# itself as a login item (SMAppService) on its first launch. Signed with
# the same identity/hardened-runtime as the CLI so it rides the one
# notarisation chain.
# ---------------------------------------------------------------------------
MENU_APP_NAME := Tainer Menu.app
MENU_APP      := $(BUILD_DIR)/$(MENU_APP_NAME)
MENU_SRC_APP  := apps/menu-macos/build/$(MENU_APP_NAME)

menu-app:
	@mkdir -p $(BUILD_DIR)
	apps/menu-macos/scripts/make-app.sh --app-version $(MENU_VERSION)
	rm -rf "$(MENU_APP)"
	cp -R "$(MENU_SRC_APP)" "$(MENU_APP)"
	@if [ "$(SIGN_IDENTITY)" = "-" ]; then \
		echo "warning: TAINER_SIGNING_IDENTITY unset, ad-hoc signing menu app (NOT notarisable)"; \
	fi
	codesign $(SIGN_FLAGS_BASE) --sign "$(SIGN_IDENTITY)" "$(MENU_APP)"
	@echo "Built $(MENU_APP)"

# Builds cyberstack's pkg-root via its own Makefile, then copies the
# tree into our staging area + drops the tainer CLI on top.
pkg-full-root: sign menu-app
	@if [ ! -d "$(CYBERSTACK_REPO)" ]; then \
		echo "pkg-full-root: CYBERSTACK_REPO=$(CYBERSTACK_REPO) is not a directory" >&2; \
		echo "  set CS_REPO=/abs/path/to/cyber-stack or 'ln -s' a sibling checkout" >&2; \
		exit 1; \
	fi
	@echo "==> building cyberstack pkg-root..."
	$(MAKE) -C $(CYBERSTACK_REPO) pkg-root
	rm -rf $(PKG_FULL_ROOT) $(PKG_FULL_SCRIPTS)
	mkdir -p $(PKG_FULL_ROOT) $(PKG_FULL_SCRIPTS)
	# Start from cyberstack's tree (so we get cyberstackd, gvproxy,
	# vfkit, vmnet-helper, boot disk, install-cyberstack-pf.sh).
	cp -R $(CYBERSTACK_REPO)/dist/pkg-root/. $(PKG_FULL_ROOT)/
	# Layer the tainer CLI on top.
	install -m 0755 $(BIN_DIR)/tainer $(PKG_FULL_ROOT)/opt/tainer/bin/
	# Bundle the *.tainer.me wildcard cert (first run provisions HTTPS).
	$(call bundle-certs,$(PKG_FULL_ROOT))
	# Menu-bar app in /Applications. No launchd plist: the app is its own
	# login item, registered on the first launch postinstall performs.
	mkdir -p "$(PKG_FULL_ROOT)/Applications"
	cp -R "$(MENU_APP)" "$(PKG_FULL_ROOT)/Applications/"
	# The uninstaller ships with the product so any machine can be
	# cleaned without a checkout: sudo bash /opt/tainer/bin/tainer-uninstall.sh
	install -m 0755 packaging/scripts/tainer-uninstall.sh $(PKG_FULL_ROOT)/opt/tainer/bin/
	# Combined postinstall — does cyberstack's setup PLUS the symlink.
	install -m 0755 packaging/scripts/postinstall-full $(PKG_FULL_SCRIPTS)/postinstall
	install -m 0755 packaging/scripts/preinstall-menu $(PKG_FULL_SCRIPTS)/preinstall
	@echo "pkg-full-root assembled at $(PKG_FULL_ROOT)"
	@du -sh $(PKG_FULL_ROOT)/opt/* 2>/dev/null

pkg-full: pkg-full-root
	mkdir -p $(BUILD_DIR)
	pkgbuild \
		--root $(PKG_FULL_ROOT) \
		--scripts $(PKG_FULL_SCRIPTS) \
		--identifier $(PKG_FULL_IDENTIFIER) \
		--version $(VERSION) \
		--install-location / \
		--component-plist packaging/installer/pkg-full-components.plist \
		$(PKG_FULL_OUT)
	@echo "Built $(PKG_FULL_OUT) (unsigned)"

pkg-full-signed: require-sign-identity preflight-control-image pkg-full
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_FULL_OUT) $(PKG_FULL_OUT).signed
	mv $(PKG_FULL_OUT).signed $(PKG_FULL_OUT)

pkg-full-notarised: pkg-full-signed
	xcrun notarytool submit $(PKG_FULL_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_FULL_OUT)

# ---------------------------------------------------------------------------
# Menu-only package: just Tainer Menu.app, so the menu
# can update on its own cadence (pkg identifier io.cyber5.tainer.menu,
# versioned by MENU_VERSION). Same signed/notarised chain as the full pack.
# ---------------------------------------------------------------------------
PKG_MENU_ROOT    := $(BUILD_DIR)/pkg-menu-root
PKG_MENU_SCRIPTS := $(BUILD_DIR)/pkg-menu-scripts
PKG_MENU_NAME    := tainer-menu-$(MENU_VERSION).pkg
PKG_MENU_OUT     := $(BUILD_DIR)/$(PKG_MENU_NAME)
PKG_DIST_MENU_NAME := tainer-menu-dist-$(MENU_VERSION).pkg
PKG_DIST_MENU_OUT  := $(BUILD_DIR)/$(PKG_DIST_MENU_NAME)

pkg-menu-root: menu-app
	rm -rf $(PKG_MENU_ROOT) $(PKG_MENU_SCRIPTS)
	mkdir -p $(PKG_MENU_ROOT)/Applications $(PKG_MENU_SCRIPTS)
	cp -R "$(MENU_APP)" "$(PKG_MENU_ROOT)/Applications/"
	install -m 0755 packaging/scripts/postinstall-menu $(PKG_MENU_SCRIPTS)/postinstall
	install -m 0755 packaging/scripts/preinstall-menu $(PKG_MENU_SCRIPTS)/preinstall
	@echo "pkg-menu-root assembled at $(PKG_MENU_ROOT)"

pkg-menu: pkg-menu-root
	mkdir -p $(BUILD_DIR)
	pkgbuild \
		--root $(PKG_MENU_ROOT) \
		--scripts $(PKG_MENU_SCRIPTS) \
		--identifier io.cyber5.tainer.menu \
		--version $(MENU_VERSION) \
		--install-location / \
		--component-plist packaging/installer/pkg-full-components.plist \
		$(PKG_MENU_OUT)
	@echo "Built $(PKG_MENU_OUT) (unsigned)"

pkg-menu-signed: require-sign-identity preflight-control-image pkg-menu
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_MENU_OUT) $(PKG_MENU_OUT).signed
	mv $(PKG_MENU_OUT).signed $(PKG_MENU_OUT)

pkg-menu-notarised: pkg-menu-signed
	xcrun notarytool submit $(PKG_MENU_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_MENU_OUT)

pkg-dist-menu: pkg-menu
	rm -rf $(BUILD_DIR)/resources-menu
	cp -R packaging/installer/resources $(BUILD_DIR)/resources-menu
	cp packaging/installer/resources-menu/*.html $(BUILD_DIR)/resources-menu/
	sed -e 's/@VERSION@/$(MENU_VERSION)/' -e 's/@COMPONENT_PKG@/$(PKG_MENU_NAME)/' \
		packaging/installer/distribution-menu.xml > $(BUILD_DIR)/distribution-menu.xml
	productbuild \
		--distribution $(BUILD_DIR)/distribution-menu.xml \
		--resources $(BUILD_DIR)/resources-menu \
		--package-path $(BUILD_DIR) \
		$(PKG_DIST_MENU_OUT)
	@echo "Built $(PKG_DIST_MENU_OUT) (unsigned distribution pkg)"

pkg-dist-menu-signed: require-sign-identity preflight-control-image pkg-dist-menu
	@if [ -z "$(INSTALLER_SIGN_IDENTITY)" ]; then \
		echo "set TAINER_SIGNING_INSTALLER_IDENTITY" >&2; exit 1; \
	fi
	productsign --sign "$(INSTALLER_SIGN_IDENTITY)" \
		$(PKG_DIST_MENU_OUT) $(PKG_DIST_MENU_OUT).signed
	mv $(PKG_DIST_MENU_OUT).signed $(PKG_DIST_MENU_OUT)

pkg-dist-menu-notarised: pkg-dist-menu-signed
	xcrun notarytool submit $(PKG_DIST_MENU_OUT) \
		--keychain-profile "$(NOTARY_PROFILE)" --wait
	xcrun stapler staple $(PKG_DIST_MENU_OUT)

# release-files assembles dist/release for upload to get.tainer.dev from the
# notarised distribution pkgs. Needs RELEASE_NOTES and MENU_NOTES (one
# paragraph each); MENU_MIN_TAINER defaults to VERSION.
release-files:
	VERSION="$(VERSION)" \
		TAINER_DIST_PKG="$(PKG_DIST_OUT)" \
		scripts/release-files.sh $(RELEASE_DIR)

verify-pkg-full:
	@pkgutil --check-signature $(PKG_FULL_OUT) || true
	@echo
	@spctl --assess --type install --verbose=2 $(PKG_FULL_OUT) 2>&1 || true
	@echo
	@pkgutil --payload-files $(PKG_FULL_OUT) | sort

# ---------------------------------------------------------------------------
# Linux .deb (amd64 + arm64) via nfpm.
#
# cyberstackd is built here from $(CYBERSTACK_REPO) with explicit `go build -o`
# because cyber-stack's `make cross` is a compile gate that discards binaries.
# Prereq: run `make -C $(CYBERSTACK_REPO) cross` first so a broken engine tree
# fails before packaging. First run needs network (nfpm is fetched by `go run`
# at a pinned version).
# ---------------------------------------------------------------------------
NFPM_VERSION := v2.41.3
LINUX_ARCHES := amd64 arm64
LINUX_STAGE  := $(BUILD_DIR)/linux-stage
MENU_LINUX_DIR := $(BUILD_DIR)/menu-linux

# Compiles the cgo tray app on the Linux builder (TAINER_LINUX_BUILDER).
# Binaries are cached in $(MENU_LINUX_DIR); rerun only when cmd/tainer-menu changes.
.PHONY: menu-linux
menu-linux:
	scripts/menu-linux-remote.sh $(VERSION) $(CURDIR)/$(MENU_LINUX_DIR)

linux-dist:
	@if [ ! -f "$(CYBERSTACK_REPO)/cmd/cyberstackd/main.go" ]; then \
		echo "linux-dist: CYBERSTACK_REPO=$(CYBERSTACK_REPO) is not a cyber-stack checkout" >&2; \
		echo "  set CS_REPO=/abs/path/to/cyber-stack and run 'make -C <that path> cross' first" >&2; \
		exit 1; \
	fi
	rm -rf $(LINUX_STAGE)
	@for arch in $(LINUX_ARCHES); do \
		set -e; \
		echo "==> linux/$$arch"; \
		mkdir -p $(LINUX_STAGE); \
		rm -f $(LINUX_STAGE)/tainer-menu; \
		if [ -f $(MENU_LINUX_DIR)/$$arch/tainer-menu ]; then \
			if [ "$$(cat $(MENU_LINUX_DIR)/$$arch/VERSION 2>/dev/null)" != "$(VERSION)" ]; then echo "linux-dist: the $$arch menu binary is not stamped $(VERSION); run 'make menu-linux' first" >&2; exit 1; fi; \
			cp $(MENU_LINUX_DIR)/$$arch/tainer-menu $(LINUX_STAGE)/tainer-menu; \
		elif [ "$$arch" = amd64 ]; then echo "linux-dist: $(MENU_LINUX_DIR)/amd64/tainer-menu is missing; run 'make menu-linux' first" >&2; exit 1; \
		else echo "linux-dist: no $$arch menu binary; this deb ships without the tray app (see 'make menu-linux')" >&2; fi; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -ldflags '$(LDFLAGS)' -o $(LINUX_STAGE)/tainer ./cmd/tainer; \
		( cd $(CYBERSTACK_REPO) && GOOS=linux GOARCH=$$arch go build -tags containers_image_openpgp -o $(CURDIR)/$(LINUX_STAGE)/cyberstackd ./cmd/cyberstackd ); \
		test -s $(LINUX_STAGE)/cyberstackd || { echo "linux-dist: cyberstackd build for $$arch produced no binary" >&2; exit 1; }; \
		awk '/^[a-z]/{k=$$1} END{exit k!="contents:"}' packaging/linux/nfpm.yaml || { echo "linux-dist: contents: must stay last in nfpm.yaml" >&2; exit 1; }; \
		cp packaging/linux/nfpm.yaml $(BUILD_DIR)/nfpm-$$arch.yaml; \
		if [ -f $(LINUX_STAGE)/tainer-menu ]; then cat packaging/linux/nfpm-menu.yaml.in >> $(BUILD_DIR)/nfpm-$$arch.yaml; fi; \
		ARCH=$$arch VERSION=$(VERSION) \
			go run github.com/goreleaser/nfpm/v2/cmd/nfpm@$(NFPM_VERSION) package \
			--packager deb --config $(BUILD_DIR)/nfpm-$$arch.yaml \
			--target $(BUILD_DIR)/tainer_$(VERSION)_$$arch.deb; \
		if [ -f $(LINUX_STAGE)/tainer-menu ]; then ar p $(BUILD_DIR)/tainer_$(VERSION)_$$arch.deb data.tar.gz | tar tz | grep -q /opt/tainer/bin/tainer-menu || { echo "linux-dist: the $$arch deb is missing the menu app" >&2; exit 1; }; fi; \
	done
	@ls -l $(BUILD_DIR)/tainer_$(VERSION)_*.deb

# One command for a whole release: full pkg, menu pkg, channel files.
# Fails fast on missing notes, identities or control image before any build.
# Optional RELEASE_DEST copies the finished folder there (for example a local
# get.tainer.dev docroot checkout); otherwise it stays in dist/release.
# Publish the built release to the channel repo (../tainer-get): latest.json,
# versions.txt, build commit + vX.Y.Z tag, pkg as the release's asset. Deploy
# is still deliberate: ../tainer-get/scripts/promote vX.Y.Z.
.PHONY: publish-channel
publish-channel:
	scripts/publish-channel.sh $(VERSION)

.PHONY: release
release:
	$(MAKE) require-sign-identity preflight-control-image
	$(MAKE) pkg-dist-notarised
	$(MAKE) release-files
	@if [ -n "$(RELEASE_DEST)" ]; then \
		mkdir -p "$(RELEASE_DEST)" && cp -R $(RELEASE_DIR)/. "$(RELEASE_DEST)/" && \
		echo "release $(VERSION): files copied to $(RELEASE_DEST)"; \
	else \
		echo "release $(VERSION) ready: upload $(RELEASE_DIR)/ to get.tainer.dev"; \
	fi
