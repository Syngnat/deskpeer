#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
IOS_DIR="${ROOT_DIR}/ios"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/out}"

VERSION="${IOS_VERSION:-$(python3 -c 'import json; print(json.load(open("'"${ROOT_DIR}"'/mygo.json"))["version"])')}"
BUILD_NUMBER="${IOS_BUILD_NUMBER:-$(sed -n 's/.*versionCode = \([0-9][0-9]*\).*/\1/p' "${ROOT_DIR}/android/app/build.gradle.kts" | head -n1)}"
if [ -z "${BUILD_NUMBER}" ]; then
  BUILD_NUMBER="${VERSION##*.}"
fi
DERIVED_DIR="${IOS_DIR}/.build/xcode-derived"
SOURCE_PACKAGES_DIR="${IOS_SOURCE_PACKAGES_DIR:-${IOS_DIR}/.build/source-packages}"
BUILD_CONFIG="${IOS_BUILD_CONFIGURATION:-Release}"
case "${BUILD_CONFIG}" in
  Debug|Release) ;;
  *)
    echo "Unsupported IOS_BUILD_CONFIGURATION: ${BUILD_CONFIG} (expected Debug or Release)" >&2
    exit 1
    ;;
esac

if ! command -v xcodegen >/dev/null 2>&1; then
  echo "xcodegen is required (brew install xcodegen)" >&2
  exit 1
fi

if ! xcodebuild -version >/dev/null 2>&1; then
  echo "Xcode.app with iOS SDK is required to build .ipa packages" >&2
  exit 1
fi

cd "${IOS_DIR}"
xcodegen generate

rm -rf "${DERIVED_DIR}" "${OUT_DIR}/Payload"
mkdir -p "${OUT_DIR}/Payload" "${SOURCE_PACKAGES_DIR}"

xcodebuild \
  -project DeskPeer.xcodeproj \
  -scheme DeskPeer \
  -configuration "${BUILD_CONFIG}" \
  -sdk iphoneos \
  -derivedDataPath "${DERIVED_DIR}" \
  -clonedSourcePackagesDirPath "${SOURCE_PACKAGES_DIR}" \
  CODE_SIGNING_ALLOWED=NO \
  CODE_SIGNING_REQUIRED=NO \
  CODE_SIGN_IDENTITY="" \
  MARKETING_VERSION="${VERSION}" \
  CURRENT_PROJECT_VERSION="${BUILD_NUMBER}" \
  build

APP_PATH="${DERIVED_DIR}/Build/Products/${BUILD_CONFIG}-iphoneos/DeskPeer.app"
if [ ! -d "${APP_PATH}" ] || [ ! -f "${APP_PATH}/DeskPeer" ] || [ ! -f "${APP_PATH}/Info.plist" ]; then
  echo "Missing or incomplete built app at ${APP_PATH}" >&2
  exit 1
fi

cp -R "${APP_PATH}" "${OUT_DIR}/Payload/DeskPeer.app"
rm -rf "${OUT_DIR}/Payload/DeskPeer.app/_CodeSignature"

MIRROR_BASE_TRIMMED="$(printf '%s' "${DESKPEER_MIRROR_BASE:-}" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; s#/*$##')"
if [ -n "${MIRROR_BASE_TRIMMED}" ]; then
  APP_INFO_PLIST="${OUT_DIR}/Payload/DeskPeer.app/Info.plist"
  /usr/libexec/PlistBuddy -c "Set :DeskPeerMirrorBase ${MIRROR_BASE_TRIMMED}" "${APP_INFO_PLIST}" 2>/dev/null \
    || /usr/libexec/PlistBuddy -c "Add :DeskPeerMirrorBase string ${MIRROR_BASE_TRIMMED}" "${APP_INFO_PLIST}"
fi

IPA_PATH="${OUT_DIR}/deskpeer-ios-${VERSION}-unsigned.ipa"
rm -f "${IPA_PATH}"
(cd "${OUT_DIR}" && zip -qry "${IPA_PATH}" Payload)
rm -rf "${OUT_DIR}/Payload"

shasum -a 256 "${IPA_PATH}"
echo "Unsigned IPA ready: ${IPA_PATH}"
