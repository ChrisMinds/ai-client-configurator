#!/usr/bin/env bash
# Shared Gitee Go / GitHub Actions build script: installs Go 1.26.x when the
# runner has no matching toolchain, runs tests and cross-compiles the Windows
# executable with no local build paths embedded.
set -euo pipefail

GO_VERSION="${GO_VERSION:-1.26.7}"
GO_TARBALL="go${GO_VERSION}.linux-amd64.tar.gz"
GOROOT_DIR="${RUNNER_TEMP:-/tmp}/go-${GO_VERSION}"

echo "==> Workspace: $(pwd)"
if command -v go >/dev/null 2>&1 && go version | grep -q " go${GO_VERSION} "; then
  echo "==> Using preinstalled $(go version)"
else
  if [ ! -x "${GOROOT_DIR}/bin/go" ]; then
    echo "==> Downloading Go ${GO_VERSION}"
    TMP_TAR="/tmp/${GO_TARBALL}"
    if command -v curl >/dev/null 2>&1; then
      curl -fsSL "https://mirrors.aliyun.com/golang/${GO_TARBALL}" -o "${TMP_TAR}"
    else
      wget -q "https://mirrors.aliyun.com/golang/${GO_TARBALL}" -O "${TMP_TAR}"
    fi
    mkdir -p "${GOROOT_DIR}"
    tar -C "${GOROOT_DIR}" --strip-components=1 -xzf "${TMP_TAR}"
    rm -f "${TMP_TAR}"
  fi
  export GOROOT="${GOROOT_DIR}"
  export PATH="${GOROOT}/bin:${PATH}"
fi

export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
if [ -n "${GITHUB_ACTIONS:-}" ]; then
  export GOSUMDB="${GOSUMDB:-sum.golang.org}"
else
  export GOSUMDB="${GOSUMDB:-off}"
fi
export GOCACHE="${PWD}/.gocache"
export GOPATH="${PWD}/.gopath"
export GOFLAGS=""

go version

echo "==> Compiling tests for Windows (Linux runner only compiles them)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -exec=/bin/true ./...

VERSION="$(sed -n 's/^const Version = "\([^"]*\)"/\1/p' internal/app/app.go | head -n 1)"
if [ -z "${VERSION}" ]; then
  echo "Cannot read Version from internal/app/app.go" >&2
  exit 1
fi
TAG="V${VERSION}"
OUT="AI-Client-Configurator-${TAG}.exe"
echo "==> Building ${OUT}"

mkdir -p bin
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
  -trimpath -buildvcs=false -tags desktop,production \
  -ldflags "-H windowsgui -s -w" \
  -o "bin/${OUT}" .

echo "==> Code signing"
SIGN_PFX_B64="${SIGN_PFX_BASE64:-}"
SIGN_PFX_FILE="${SIGN_PFX_PATH:-}"
SIGN_PFX_PASS="${SIGN_PFX_PASSWORD:-}"
SIGN_TS_URL="${SIGN_TIMESTAMP_URL:-http://timestamp.digicert.com}"
SIGN_PRODUCT_NAME="${SIGN_PRODUCT_NAME:-AI Client Configurator}"
if [ -z "${SIGN_PFX_B64}" ] && [ -z "${SIGN_PFX_FILE}" ]; then
  echo "    skipped: SIGN_PFX_BASE64 / SIGN_PFX_PATH not set"
else
  if [ -z "${SIGN_PFX_PASS}" ]; then
    echo "SIGN_PFX_PASSWORD is required when signing is configured" >&2
    exit 1
  fi
  TMP_PFX=""
  cleanup_pfx() { if [ -n "${TMP_PFX}" ]; then rm -f "${TMP_PFX}"; fi; }
  trap cleanup_pfx EXIT
  if [ -n "${SIGN_PFX_B64}" ]; then
    TMP_PFX="$(mktemp "${TMPDIR:-/tmp}/aicc-sign-XXXXXX.p12")"
    printf '%s' "${SIGN_PFX_B64}" | tr -d '\r\n ' | base64 -d > "${TMP_PFX}"
    chmod 600 "${TMP_PFX}"
    PFX="${TMP_PFX}"
  else
    PFX="${SIGN_PFX_FILE}"
  fi
  if [ ! -f "${PFX}" ]; then
    echo "Signing certificate not found: ${PFX}" >&2
    exit 1
  fi
  if ! command -v osslsigncode >/dev/null 2>&1; then
    echo "    installing osslsigncode"
    if [ "$(id -u)" = "0" ]; then
      apt-get update -qq && apt-get install -y -qq osslsigncode
    elif command -v sudo >/dev/null 2>&1; then
      sudo apt-get update -qq && sudo apt-get install -y -qq osslsigncode
    else
      echo "osslsigncode is not installed and neither root nor sudo is available" >&2
      exit 1
    fi
  fi
  osslsigncode sign \
    -pkcs12 "${PFX}" \
    -pass "${SIGN_PFX_PASS}" \
    -n "${SIGN_PRODUCT_NAME}" \
    -h sha256 \
    -ts "${SIGN_TS_URL}" \
    -in "bin/${OUT}" \
    -out "bin/${OUT}.signed"
  mv -f "bin/${OUT}.signed" "bin/${OUT}"
  echo "    signed ${OUT}"
fi

# Fixed-name aliases let Gitee/GitHub "latest" URLs download a stable filename.
LATEST_OUT="AI-Client-Configurator-latest.exe"
cp "bin/${OUT}" "bin/${LATEST_OUT}"

(cd bin && sha256sum "${OUT}" "${LATEST_OUT}" > SHA256SUMS.txt)

echo "==> Packaging zip"
rm -rf bin/package
mkdir -p bin/package
cp "bin/${OUT}" README.md LICENSE DISCLAIMER.md PRIVACY.md THIRD_PARTY_NOTICES.md bin/package/
(cd bin/package && zip -q -9 "../AI-Client-Configurator-${TAG}-win64.zip" ./*)
rm -rf bin/package
cp "bin/AI-Client-Configurator-${TAG}-win64.zip" "bin/AI-Client-Configurator-latest-win64.zip"

echo "==> Preparing release notes"
NOTES="release-notes/${TAG}.md"
if [ -f "${NOTES}" ]; then
  cp "${NOTES}" bin/RELEASE_NOTES.md
else
  {
    echo "## ${TAG}"
    echo ""
    echo "- 由 Gitee Go 云构建自动生成的 Windows 安装包。"
    echo "- 附件包含可执行文件、校验文件与压缩包。"
  } > bin/RELEASE_NOTES.md
fi

# Export the computed tag for the Gitee Go release stage.
if [ -n "${GITEE_PARAMS:-}" ]; then
  echo "RELEASE_TAG=${TAG}" >> "${GITEE_PARAMS}"
fi

echo "==> Artifacts"
ls -la bin
cat bin/SHA256SUMS.txt
