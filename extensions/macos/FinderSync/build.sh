#!/usr/bin/env bash
set -euo pipefail

# 编译 macOS FinderSync .appex 插件并嵌入签名，供 mygo build 打包进 Zest.app/Contents/PlugIns/
ROOT="$(cd "$(dirname "$0")" && pwd)"
OUT_DIR="${1:-${ROOT}/build}"
ARCH="${ARCH:-$(uname -m)}"
SIGN_IDENTITY="${SIGN_IDENTITY:--}"
APPEX="${OUT_DIR}/ZestFinderSync.appex"
CONTENTS="${APPEX}/Contents"
MACOS_DIR="${CONTENTS}/MacOS"
BIN="${MACOS_DIR}/ZestFinderSync"

rm -rf "${APPEX}"
mkdir -p "${MACOS_DIR}"
SDK_PATH="$(xcrun --show-sdk-path)"

compile_arch() {
  local target_arch="$1"
  local out_bin="$2"
  swiftc \
    -module-name ZestFinderSync \
    -parse-as-library \
    -application-extension \
    -target "${target_arch}-apple-macos13.0" \
    -sdk "${SDK_PATH}" \
    -framework Cocoa \
    -framework Foundation \
    -framework FinderSync \
    -framework UniformTypeIdentifiers \
    -Xlinker -e -Xlinker _NSExtensionMain \
    "${ROOT}/FinderSync.swift" \
    -o "${out_bin}"
}

case "${ARCH}" in
  universal)
    compile_arch "arm64" "${BIN}.arm64"
    compile_arch "x86_64" "${BIN}.x86_64"
    lipo -create -output "${BIN}" "${BIN}.arm64" "${BIN}.x86_64"
    rm -f "${BIN}.arm64" "${BIN}.x86_64"
    ;;
  arm64|x86_64)
    compile_arch "${ARCH}" "${BIN}"
    ;;
  amd64)
    compile_arch "x86_64" "${BIN}"
    ;;
  *)
    echo "unsupported ARCH: ${ARCH}" >&2
    exit 1
    ;;
esac

cp "${ROOT}/Info.plist" "${CONTENTS}/Info.plist"
codesign --force --sign "${SIGN_IDENTITY}" --entitlements "${ROOT}/FinderSync.entitlements" "${APPEX}"

echo "已生成并预签 FinderSync 扩展包 (${ARCH}): ${APPEX}"
