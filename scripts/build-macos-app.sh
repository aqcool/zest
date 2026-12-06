#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "${ROOT}"

WITH_DMG=0
INSTALL_APP=0
NO_REGISTER=0
SIGN_IDENTITY="${SIGN_IDENTITY:-}"
PLATFORM="${PLATFORM:-}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dmg)
      WITH_DMG=1
      shift
      ;;
    --install)
      INSTALL_APP=1
      shift
      ;;
    --no-register)
      NO_REGISTER=1
      shift
      ;;
    --sign)
      SIGN_IDENTITY="$2"
      shift 2
      ;;
    --platform)
      PLATFORM="$2"
      shift 2
      ;;
    *)
      echo "未知参数: $1" >&2
      echo "用法: $0 [--dmg] [--install] [--no-register] [--sign <identity>] [--platform <darwin/arm64|darwin/amd64|darwin/universal>]" >&2
      exit 1
      ;;
  esac
done

if [[ -z "${PLATFORM}" ]]; then
  if [[ "$(uname -m)" == "arm64" ]]; then
    PLATFORM="darwin/arm64"
  else
    PLATFORM="darwin/amd64"
  fi
fi

case "${PLATFORM}" in
  darwin/arm64)
    EXT_ARCH="arm64"
    ;;
  darwin/amd64)
    EXT_ARCH="x86_64"
    ;;
  darwin/universal)
    EXT_ARCH="universal"
    ;;
  *)
    echo "不支持的平台参数: ${PLATFORM}" >&2
    exit 1
    ;;
esac

if [[ -z "${SIGN_IDENTITY}" ]]; then
  SIGN_IDENTITY="$(security find-identity -v -p codesigning 2>/dev/null | sed -n 's/.*"\(.*\)".*/\1/p' | head -n 1 || true)"
  if [[ -z "${SIGN_IDENTITY}" ]]; then
    SIGN_IDENTITY="-"
  fi
fi

echo "==> 1/4 编译并预签 FinderSync 扩展 (arch=${EXT_ARCH}, sign=${SIGN_IDENTITY})"
ARCH="${EXT_ARCH}" SIGN_IDENTITY="${SIGN_IDENTITY}" \
  "${ROOT}/extensions/macos/FinderSync/build.sh" "${ROOT}/extensions/macos/FinderSync/build"

echo "==> 2/4 构建 Zest.app (${PLATFORM})"
DMG_FLAG="-skip-dmg"
if [[ "${WITH_DMG}" -eq 1 ]]; then
  DMG_FLAG=""
fi

BUILD_ARGS=(-platform "${PLATFORM}" -sign "${SIGN_IDENTITY}" -skip-notarize)
if [[ -n "${DMG_FLAG}" ]]; then
  BUILD_ARGS+=("${DMG_FLAG}")
fi

go tool mygo build "${BUILD_ARGS[@]}"

APP_BUNDLE="${ROOT}/build/Zest.app"
if [[ ! -d "${APP_BUNDLE}" ]]; then
  APP_BUNDLE="$(find "${ROOT}/build" -maxdepth 3 -name "Zest.app" -type d | head -n 1 || true)"
fi
if [[ -z "${APP_BUNDLE}" || ! -d "${APP_BUNDLE}" ]]; then
  echo "未找到构建产物 Zest.app" >&2
  exit 1
fi

echo "==> 3/4 校验主应用与嵌套扩展签名: ${APP_BUNDLE}"
codesign --verify --deep --strict "${APP_BUNDLE}"

if [[ "${NO_REGISTER}" -eq 1 ]]; then
  echo "==> 已按 --no-register 跳过系统扩展注册"
  exit 0
fi

TARGET_APP="${APP_BUNDLE}"
if [[ "${INSTALL_APP}" -eq 1 ]]; then
  echo "==> 安装到 /Applications/Zest.app"
  pkill -x "Zest" 2>/dev/null || true
  sleep 0.3
  pluginkit -r "${APP_BUNDLE}/Contents/PlugIns/ZestFinderSync.appex" 2>/dev/null || true
  rm -rf "/Applications/Zest.app"
  ditto "${APP_BUNDLE}" "/Applications/Zest.app"
  TARGET_APP="/Applications/Zest.app"
fi

echo "==> 4/4 向 LaunchServices 与 pluginkit 注册 FinderSync 扩展"
killall ZestFinderSync 2>/dev/null || true

LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
if [[ -x "${LSREGISTER}" ]]; then
  "${LSREGISTER}" -f "${TARGET_APP}"
fi

APPEX_IN_APP="${TARGET_APP}/Contents/PlugIns/ZestFinderSync.appex"
pluginkit -e ignore -i io.github.zestapp.zest.findersync 2>/dev/null || true
pluginkit -a "${APPEX_IN_APP}"
pluginkit -e use -i io.github.zestapp.zest.findersync
killall Finder 2>/dev/null || true
sleep 1
pluginkit -m -v -A -i io.github.zestapp.zest.findersync
