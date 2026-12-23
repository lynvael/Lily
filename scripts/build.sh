#!/usr/bin/env bash
#
# Builds the Lily desktop application (bin/lily.exe + bin/onnxruntime.dll).
# Runs in Git Bash / MSYS2 on Windows; portable to Linux later.
#
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: scripts/build.sh [options]

Builds the Lily desktop binary with `wails3 task build` from the repository
root and verifies the result.

Output:
  bin/lily.exe          desktop executable (Windows; bin/lily on other OSes)
  bin/onnxruntime.dll   ONNX Runtime DLL next to the executable (cgo builds)

Options:
  --no-cgo           Build with CGO_ENABLED=0 (pure Go). No gcc or ONNX Runtime
                     is required; voice is unavailable at runtime.
  --skip-ort-fetch   Do not download ONNX Runtime when onnxruntime.dll is
                     missing; the build continues with a warning and voice is
                     unavailable unless the DLL is provided separately.
  -h, --help         Show this help and exit.

Requirements (see README.md):
  - Go 1.27.5 and Node 26 (node + npm) on PATH.
  - Wails v3 CLI:
      go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
    The script also looks for wails3 in GOBIN / GOPATH/bin when it is not on
    PATH.
  - cgo builds (default) need gcc; on Windows install MSYS2/MinGW-w64. Typical
    MSYS2/MinGW-w64 bin directories are added to PATH for the build
    automatically. Use --no-cgo to skip cgo and voice.

Environment: CGO_ENABLED is exported as 1 (default) or 0 (--no-cgo).
EOF
}

log() {
  printf '==> %s\n' "$*"
}

warn() {
  printf 'WARNING: %s\n' "$*" >&2
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

is_windows() {
  case "$(uname -s 2>/dev/null || printf unknown)" in
    MINGW* | MSYS* | CYGWIN* | Windows_NT) return 0 ;;
    *) return 1 ;;
  esac
}

to_posix_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -u "$1"
  else
    printf '%s\n' "$1"
  fi
}

to_native_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -w "$1"
  else
    printf '%s\n' "$1"
  fi
}

no_cgo=0
skip_ort_fetch=0
for arg in "$@"; do
  case "$arg" in
    --no-cgo) no_cgo=1 ;;
    --skip-ort-fetch) skip_ort_fetch=1 ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      printf 'ERROR: unknown option: %s\n\n' "$arg" >&2
      usage >&2
      exit 2
      ;;
  esac
done

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [ ! -f "$repo_root/Taskfile.yml" ]; then
  die "Taskfile.yml not found at $repo_root; cannot locate the repository root."
fi

require_command() {
  local name="$1"
  local hint="$2"
  if ! command -v "$name" >/dev/null 2>&1; then
    die "$name not found on PATH. $hint"
  fi
}

require_command go "Install Go 1.27.5 (see README.md Requirements) and make sure it is on PATH."
require_command node "Install Node 26 (see README.md Requirements) and make sure it is on PATH."
require_command npm "Install Node 26 with npm (see README.md Requirements) and make sure npm is on PATH."

# wails3: PATH first, then GOBIN, then GOPATH/bin.
find_wails3() {
  local gobin gopath candidate
  if command -v wails3 >/dev/null 2>&1; then
    command -v wails3
    return 0
  fi
  if is_windows && command -v wails3.exe >/dev/null 2>&1; then
    command -v wails3.exe
    return 0
  fi

  gobin="$(go env GOBIN 2>/dev/null || true)"
  if [ -n "$gobin" ]; then
    if is_windows; then
      candidate="${gobin//\\//}/wails3.exe"
    else
      candidate="$gobin/wails3"
    fi
    if [ -x "$candidate" ]; then
      to_posix_path "$candidate"
      return 0
    fi
  fi

  gopath="$(go env GOPATH 2>/dev/null || true)"
  if [ -n "$gopath" ]; then
    if is_windows; then
      gopath="${gopath%%;*}"
      gopath="${gopath//\\//}"
      candidate="$gopath/bin/wails3.exe"
    else
      gopath="${gopath%%:*}"
      candidate="$gopath/bin/wails3"
    fi
    if [ -x "$candidate" ]; then
      to_posix_path "$candidate"
      return 0
    fi
  fi

  return 1
}

wails3="$(find_wails3 || true)"
if [ -z "$wails3" ]; then
  cat >&2 <<'EOF'
ERROR: wails3 CLI not found on PATH or in GOBIN / GOPATH/bin.

Install the Wails v3 CLI:
  go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0

Make sure %GOPATH%\bin (Windows) or $GOPATH/bin is on PATH, or keep the
wails3 binary in GOPATH/bin - this script checks there too.
EOF
  exit 1
fi

# The Taskfile invokes `wails3` by name (bindings, syso, icons), so its
# directory must be on PATH for the child build process.
wails3_dir="$(dirname "$wails3")"
case ":$PATH:" in
  *":$wails3_dir:"*) ;;
  *) export PATH="$wails3_dir:$PATH" ;;
esac
log "Using wails3: $wails3"

# cgo builds need gcc; fall back to typical MSYS2/MinGW-w64 install locations.
if [ "$no_cgo" -eq 0 ]; then
  gcc_found=""
  if command -v gcc >/dev/null 2>&1; then
    gcc_found="$(command -v gcc)"
  elif is_windows; then
    for dir in \
      /c/msys64/ucrt64/bin \
      /c/msys64/mingw64/bin \
      /c/mingw64/bin \
      C:/msys64/ucrt64/bin \
      C:/msys64/mingw64/bin \
      C:/mingw64/bin; do
      if [ -x "$dir/gcc.exe" ]; then
        export PATH="$dir:$PATH"
        gcc_found="$dir/gcc.exe"
        break
      fi
    done
    if [ -n "$gcc_found" ]; then
      log "Using MinGW toolchain: $gcc_found (added to PATH for this build)"
    fi
  fi

  if [ -z "$gcc_found" ]; then
    cat >&2 <<'EOF'
ERROR: gcc not found on PATH or in typical MinGW-w64 locations
(/c/msys64/ucrt64/bin, /c/msys64/mingw64/bin, /c/mingw64/bin).

The default build uses cgo (local voice) and needs a C compiler.
On Windows install MSYS2 (https://www.msys2.org) and a MinGW-w64 GCC toolchain:
  pacman -S mingw-w64-ucrt-x86_64-gcc
Then rerun this script, or build without voice:
  scripts/build.sh --no-cgo
EOF
    exit 1
  fi
fi

# ONNX Runtime DLL: fetch it when missing unless --skip-ort-fetch is set.
ort_dll="$repo_root/third_party/onnxruntime/win-x64/onnxruntime.dll"
if [ "$no_cgo" -eq 0 ]; then
  if [ ! -f "$ort_dll" ]; then
    if [ "$skip_ort_fetch" -eq 1 ]; then
      warn "ONNX Runtime DLL not found: $ort_dll"
      warn "Continuing without it (--skip-ort-fetch); voice will be unavailable at runtime unless the DLL is provided."
    elif is_windows; then
      fetch_ps1="$repo_root/scripts/fetch-onnxruntime.ps1"
      if [ ! -f "$fetch_ps1" ]; then
        die "ONNX Runtime DLL is missing ($ort_dll) and scripts/fetch-onnxruntime.ps1 was not found. Rerun with --skip-ort-fetch to build without the DLL (voice will be unavailable)."
      fi
      ps_exe=""
      if command -v powershell.exe >/dev/null 2>&1; then
        ps_exe="powershell.exe"
      elif command -v pwsh >/dev/null 2>&1; then
        ps_exe="pwsh"
      elif command -v pwsh.exe >/dev/null 2>&1; then
        ps_exe="pwsh.exe"
      elif command -v powershell >/dev/null 2>&1; then
        ps_exe="powershell"
      fi
      if [ -z "$ps_exe" ]; then
        die "ONNX Runtime DLL is missing ($ort_dll) and PowerShell (powershell.exe or pwsh) was not found to run scripts/fetch-onnxruntime.ps1. Install PowerShell, run the script manually, or rerun with --skip-ort-fetch (voice will be unavailable)."
      fi
      fetch_ps1_native="$(to_native_path "$fetch_ps1")"
      log "ONNX Runtime DLL not found; fetching pinned ONNX Runtime 1.31.1 via scripts/fetch-onnxruntime.ps1 ..."
      set +e
      "$ps_exe" -NoProfile -ExecutionPolicy Bypass -File "$fetch_ps1_native" -Version 1.31.1
      fetch_status=$?
      set -e
      if [ "$fetch_status" -ne 0 ] || [ ! -f "$ort_dll" ]; then
        die "Failed to fetch ONNX Runtime (scripts/fetch-onnxruntime.ps1 exit code $fetch_status). Check network access, run scripts/fetch-onnxruntime.ps1 manually, or rerun with --skip-ort-fetch to build without the DLL (voice will be unavailable)."
      fi
    else
      warn "ONNX Runtime provisioning is Windows-only; $ort_dll is missing, continuing without it."
    fi
  fi
fi

cd "$repo_root"

cgo_enabled=1
if [ "$no_cgo" -eq 1 ]; then
  cgo_enabled=0
fi
export CGO_ENABLED="$cgo_enabled"

if [ "$no_cgo" -eq 1 ]; then
  log "Building desktop app with CGO_ENABLED=0 (no cgo, voice unavailable)"
else
  log "Building desktop app with CGO_ENABLED=1 (cgo, voice enabled)"
fi

set +e
"$wails3" task build
build_status=$?
set -e
if [ "$build_status" -ne 0 ]; then
  printf 'ERROR: wails3 task build failed with exit code %s.\n' "$build_status" >&2
  exit "$build_status"
fi

if is_windows; then
  exe_name="lily.exe"
  run_hint='.\bin\lily.exe'
else
  exe_name="lily"
  run_hint='./bin/lily'
fi
exe_path="$repo_root/bin/$exe_name"
if [ ! -f "$exe_path" ]; then
  die "Build finished but $exe_path was not found."
fi

size_bytes="$(wc -c < "$exe_path" | tr -d '[:space:]')"
size_mb="$(awk -v bytes="$size_bytes" 'BEGIN { printf "%.2f", bytes / 1048576 }')"

printf '\n'
log "Build succeeded"
printf 'Binary:       %s (%s MB)\n' "$exe_path" "$size_mb"
if [ "$no_cgo" -eq 1 ]; then
  printf 'Voice:        unavailable (--no-cgo build, CGO_ENABLED=0; gcc and ONNX Runtime not needed)\n'
else
  bin_dll="$repo_root/bin/onnxruntime.dll"
  if [ -f "$bin_dll" ]; then
    printf 'ONNX Runtime: %s (present)\n' "$bin_dll"
  else
    warn "bin/onnxruntime.dll not found next to the binary; voice will be unavailable at runtime."
    warn "Rerun scripts/build.sh without --skip-ort-fetch (or run: wails3 task fetch:onnxruntime) and rebuild."
  fi
fi
printf 'Run:          %s\n' "$run_hint"
