#!/usr/bin/env bash
# Shared Gitee Go build script: installs Go 1.26.x, runs tests and
# cross-compiles the Windows executable with no local build paths embedded.
set -euo pipefail

GO_VERSION="${GO_VERSION:-1.26.7}"
GO_TARBALL="go${GO_VERSION}.linux-amd64.tar.gz"
GOROOT_DIR="${RUNNER_TEMP:-/tmp}/go-${GO_VERSION}"

echo "==> Workspace: $(pwd)"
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
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-off}"
export GOCACHE="${PWD}/.gocache"
export GOPATH="${PWD}/.gopath"
export GOFLAGS=""

go version

echo "==> Compiling tests for Windows (Linux runner only compiles them)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -exec=/bin/true ./......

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

(cd bin && sha256sum "${OUT}" > SHA256SUMS.txt)

echo "==> Packaging zip"
rm -rf bin/package
mkdir -p bin/package
cp "bin/${OUT}" README.md LICENSE DISCLAIMER.md PRIVACY.md THIRD_PARTY_NOTICES.md bin/package/
(cd bin/package && zip -q -9 "../AI-Client-Configurator-${TAG}-win64.zip" ./*)
rm -rf bin/package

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

# Export the computed tag as a pipeline-level parameter for the release stage.
PARAMS_FILE="${GITEE_PARAMS:-GITEE_PARAMS}"
echo "RELEASE_TAG=${TAG}" >> "${PARAMS_FILE}"

echo "==> Artifacts"
ls -la bin
cat bin/SHA256SUMS.txt
