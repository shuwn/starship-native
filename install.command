#!/bin/bash
# Usage: bash install.command [--build]
set -euo pipefail
cd "$(dirname "$0")"
src="$PWD"
dest="$HOME/.config/starship"
cfg="${STARSHIP_CONFIG:-$HOME/.config/starship.toml}"
native="$dest/prompt_context"
fail() { printf '%s\n' "$*" >&2; exit 1; }

[[ "$(uname -s)" == Darwin ]] || fail "This installer is for macOS."
case "$(uname -m)" in
    arm64) arch=arm64 ;;
    x86_64) arch=amd64
        if [[ "$(sysctl -in sysctl.proc_translated 2>/dev/null || true)" == 1 ]]; then arch=arm64; fi ;;
    *) fail "Unsupported architecture." ;;
esac
[[ -d "$dest" && -f "$cfg" && ! -L "$cfg" && ! -L "$native" ]] ||
    fail "Could not find the existing Starship config, or config/binary is a symlink. No changes made."
[[ ! -e "$native" || -f "$native" ]] || fail "Existing native target is not a regular file."
if [[ $# -gt 1 || ( $# -eq 1 && "$1" != --build ) ]]; then fail "Usage: bash install.command [--build]"; fi

cfg_tmp="$(mktemp "$(dirname "$cfg")/.starship-native.XXXXXX")"
bin_tmp="$(mktemp "$dest/.prompt-context.XXXXXX")"
backup=""
committed=0
rollback() {
    local rc=$?
    if (( rc != 0 && committed == 1 )); then
        printf 'Installation failed; restoring files from %s\n' "$backup" >&2
        /bin/cp -p "$backup/starship.toml" "$cfg_tmp" && /bin/mv -f "$cfg_tmp" "$cfg" || true
        if [[ -f "$backup/prompt_context" ]]; then
            /bin/cp -p "$backup/prompt_context" "$bin_tmp" && /bin/mv -f "$bin_tmp" "$native" || true
        else /bin/rm -f "$native" || true; fi
    fi
    /bin/rm -f "$cfg_tmp" "$bin_tmp"
    exit "$rc"
}
trap rollback EXIT

# Patch only the known command lines and shells; abort on unexpected layouts.
awk -f "$src/patch-config.awk" "$cfg" > "$cfg_tmp" ||
    fail "The four context sections differ from the reviewed configuration. No changes made."
chmod "$(stat -f '%Lp' "$cfg")" "$cfg_tmp"
if [[ "${1:-}" == --build ]]; then
    command -v go >/dev/null && [[ "$(go version)" == "go version go"* ]] ||
        fail "Install the official Go compiler first, then rerun --build."
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" GOTOOLCHAIN=local go build -trimpath -ldflags='-s -w' -o "$bin_tmp" "$src/prompt_context.go"
else
    (cd "$src" && shasum -a 256 -c SHA256SUMS) || fail "Package checksums failed. No changes made."
    /bin/cp "$src/bin/prompt_context-darwin-$arch" "$bin_tmp"
fi
chmod 755 "$bin_tmp"
# Confirm the OS can execute the new binary before modifying either active file.
if ! test_output="$("$bin_tmp" directory)" || [[ -z "$test_output" ]]; then
    fail "Native binary could not run. No changes made. If Go is installed, use bash install.command --build."
fi

backup="$(mktemp -d "$dest/backup-native-$(date +%Y%m%d-%H%M%S).XXXXXX")"
/bin/cp -p "$cfg" "$backup/starship.toml"
if [[ -f "$native" ]]; then /bin/cp -p "$native" "$backup/prompt_context"; fi
{
    printf '#!/bin/bash\nset -euo pipefail\ncd "$(dirname "$0")"\n'
    printf 'restore() { local temp; temp="$(mktemp "$(dirname "$2")/.restore-native.XXXXXX")"; /bin/cp -p "$1" "$temp" && /bin/mv -f "$temp" "$2"; }\n'
    printf 'restore starship.toml %q\n' "$cfg"
    if [[ -f "$backup/prompt_context" ]]; then printf 'restore prompt_context %q\n' "$native"
    else printf 'printf "The unused native binary is left in place.\\n"\n'; fi
    printf 'printf "Original Starship configuration restored.\\n"\n'
} > "$backup/restore.command"
chmod 700 "$backup/restore.command"
committed=1
/bin/mv -f "$bin_tmp" "$native"
/bin/mv -f "$cfg_tmp" "$cfg"
committed=0
printf '\nNative prompt_context installed (%s).\nBackup: %s\n' "$arch" "$backup"
printf 'Restore: bash %q\n' "$backup/restore.command"
printf 'Verify in a new terminal: starship timings\n'
