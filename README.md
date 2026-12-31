# Starship Native Context

A lightweight Go replacement for a custom Python-based [Starship](https://starship.rs/) context helper on macOS. It preserves the four original context modes without requiring a Python interpreter on every prompt.

## Features

- `directory`: Home and external-volume paths, Unicode display, configurable `VL_PATH_DEPTH`.
- `node`: .node-version, .nvmrc, .tool-versions, mise.toml / .mise.toml.
- `python`: active virtual environments, Conda, .python-version, .tool-versions, mise.
- `repo`: Git repository name and linked worktrees.
- Opt-in runtime version detection via `VL_RUNTIME_PROBE=1`.
- Bounded configuration-file reads and lazy Git discovery; no persistent cache or third-party Go dependencies.

## Install on macOS

Requires Starship and the official Go toolchain for a local build. Supports Apple Silicon and Intel.

```sh
git clone https://github.com/shuwn/starship-native.git
cd starship-native
```

**Existing configuration:** the installer recognizes the original four custom `context_directory`, `context_node`, `context_python` and `context_repo` sections. It backs up your configuration and changes only the four context commands/shells, retaining all other modules and styling.

```sh
bash install.command --build
```

**New configuration:** do not overwrite an existing Starship configuration. If starting fresh, use the generic example `starship.toml` and install the executable manually:

```sh
mkdir -p "$HOME/.config/starship"
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$HOME/.config/starship/prompt_context" prompt_context.go
# Only copy this if there is no existing config:
test -e "$HOME/.config/starship.toml" || cp starship.toml "$HOME/.config/starship.toml"
```

Then open a new terminal and run `starship timings`. To restore an existing config, run the restore command printed by the installer.

The example configuration intentionally omits an unrelated local Git status helper. Existing custom status modules remain unchanged when applying the installer.

## Performance

Warm process-start-to-exit benchmark on a Linux cloud host, 30 interleaved invocations per module; medians:

| Mode | Original Python | Optimized Python | Go |
|---|---:|---:|---:|
| Directory | 42.1 ms | 20.7 ms | 2.8 ms |
| Node | 50.7 ms | 24.3 ms | 3.2 ms |
| Python | 64.3 ms | 27.3 ms | 4.3 ms |

99 output comparisons and 14 targeted cases passed against the original workflow. macOS arm64 and amd64 cross-compilation completed, but this is not an actual Mac benchmark or proof of a timeout fix. File-system latency and the separate Git status module still affect prompt performance.

## 繁體中文

此工具將 Starship 原本的 Python context 腳本改寫為 Go 原生執行檔，包含目錄縮寫、Node/Python 版本、虛擬環境與 Git worktree 顯示。請依上述說明本機編譯；安裝器會備份設定並僅調整四個 context 模組。實際 macOS 速度請使用 `starship timings` 驗證。
