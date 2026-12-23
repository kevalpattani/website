#!/usr/bin/env bash
set -euo pipefail

# Installs the pinned upstream Snoopy static site generator into .tools/bin/snoopy.
# Snoopy has no upstream license file, so its source is fetched as a pinned build
# dependency rather than redistributed in this repository.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

SNOOPY_REPO="${SNOOPY_REPO:-https://github.com/DukeAvi/Snoopy.git}"
SNOOPY_COMMIT="${SNOOPY_COMMIT:-209d8649f5ed42db7e258f014efef5fdede17df2}"
TOOLS_DIR="${REPO_ROOT}/.tools"
SRC_DIR="${TOOLS_DIR}/snoopy-src"
BIN_DIR="${TOOLS_DIR}/bin"
BIN_PATH="${BIN_DIR}/snoopy"
STAMP_FILE="${TOOLS_DIR}/snoopy.commit"

if [[ -x "${BIN_PATH}" && -f "${STAMP_FILE}" ]]; then
    CURRENT="$(cat "${STAMP_FILE}")"
    if [[ "${CURRENT}" == "${SNOOPY_COMMIT}" ]]; then
        echo "Snoopy ${SNOOPY_COMMIT:0:12} already installed at ${BIN_PATH}"
        exit 0
    fi
fi

mkdir -p "${TOOLS_DIR}" "${BIN_DIR}"

if [[ ! -d "${SRC_DIR}/.git" ]]; then
    rm -rf "${SRC_DIR}"
    git clone --no-checkout "${SNOOPY_REPO}" "${SRC_DIR}"
fi

git -C "${SRC_DIR}" fetch --depth 1 origin "${SNOOPY_COMMIT}" 2>/dev/null || git -C "${SRC_DIR}" fetch origin
git -C "${SRC_DIR}" checkout --force "${SNOOPY_COMMIT}"

ACTUAL_COMMIT="$(git -C "${SRC_DIR}" rev-parse HEAD)"
if [[ "${ACTUAL_COMMIT}" != "${SNOOPY_COMMIT}" ]]; then
    echo "ERROR: Snoopy commit mismatch: expected ${SNOOPY_COMMIT}, got ${ACTUAL_COMMIT}" >&2
    exit 1
fi

echo "Building Snoopy (${ACTUAL_COMMIT:0:12})..."
(cd "${SRC_DIR}" && go build -trimpath -o "${BIN_PATH}" .)
printf '%s\n' "${ACTUAL_COMMIT}" > "${STAMP_FILE}"
echo "Installed Snoopy at ${BIN_PATH}"
