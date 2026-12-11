#!/usr/bin/env bash
set -euo pipefail

REPO="${CARRYON_REPO:-arjunprakash027/carryon}"
VERSION="${CARRYON_VERSION:-latest}"
INSTALL_DIR="${CARRYON_INSTALL_DIR:-$HOME/.local/bin}"

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux)  echo "linux" ;;
    *)
      echo "carryon install: unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "carryon install: unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

verify_sha256() {
  local file="$1"
  local expected="$2"
  local actual=""
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    echo "carryon install: neither sha256sum nor shasum found" >&2
    exit 1
  fi
  if [ "$actual" != "$expected" ]; then
    echo "carryon install: checksum mismatch (got $actual, expected $expected)" >&2
    exit 1
  fi
}

main() {
  local os arch tag base_url archive checksums tmp_dir expected_sha
  os="$(detect_os)"
  arch="$(detect_arch)"

  if [ "$VERSION" = "latest" ]; then
    tag="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1 || true)"
    if [ -z "$tag" ]; then
      tag="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases?per_page=1" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)"
    fi
    if [ -z "$tag" ]; then
      echo "carryon install: failed to resolve latest release tag for ${REPO}" >&2
      exit 1
    fi
  else
    tag="$VERSION"
  fi

  local ver="${tag#v}"
  archive="carryon_${ver}_${os}_${arch}.tar.gz"
  checksums="checksums.txt"
  base_url="https://github.com/${REPO}/releases/download/${tag}"

  tmp_dir="$(mktemp -d)"
  trap 'rm -rf "$tmp_dir"' EXIT

  curl -fsSL "${base_url}/${archive}" -o "${tmp_dir}/${archive}"
  curl -fsSL "${base_url}/${checksums}" -o "${tmp_dir}/${checksums}"

  expected_sha="$(awk -v name="$archive" '$2 == name {print $1}' "${tmp_dir}/${checksums}")"
  if [ -z "$expected_sha" ]; then
    echo "carryon install: checksum entry for ${archive} not found in ${checksums}" >&2
    exit 1
  fi
  verify_sha256 "${tmp_dir}/${archive}" "$expected_sha"

  tar -xzf "${tmp_dir}/${archive}" -C "$tmp_dir"
  mkdir -p "$INSTALL_DIR"
  install -m 0755 "${tmp_dir}/carryon" "${INSTALL_DIR}/carryon"

  echo "Installed carryon ${tag} to ${INSTALL_DIR}/carryon"
  case ":$PATH:" in
    *":${INSTALL_DIR}:"*) ;;
    *) echo "Add ${INSTALL_DIR} to your PATH to run 'carryon' directly." ;;
  esac
}

main "$@"
