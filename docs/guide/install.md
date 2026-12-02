# Install

## Requirements

- **Docker**. Docker Desktop on Windows or macOS, or Docker Engine on Linux, version 25 or newer. envforge talks to the Docker API directly. For building images it uses the `docker` CLI, with BuildKit (`buildx`) if available.
- **The `docker` CLI and `ssh`** on your PATH. They are needed for `exec` and builds, and `ssh` for remote hosts. Docker Desktop includes the first; Windows 10/11, macOS and Linux include OpenSSH.
- **Memory**. Each node declares its own limits, and the [platform](observability.md) needs about 1.6 GiB. 8 GiB of RAM is comfortable for the examples.

Tested on Windows 11 with Docker Desktop (WSL2). The Linux builds are tested in containers on amd64 and arm64. The macOS builds compile but haven't been tested yet: reports are welcome.

## Download a release

Download the archive for your system from the [releases page](https://github.com/FabioGentili99/envforge/releases):

| System | Archive |
|--------|---------|
| Windows (x64) | `envforge_<version>_windows_amd64.zip` |
| Windows (ARM) | `envforge_<version>_windows_arm64.zip` |
| Linux (x64) | `envforge_<version>_linux_amd64.tar.gz` |
| Linux (ARM 64-bit, e.g. a Raspberry Pi 4/5 with a 64-bit OS) | `envforge_<version>_linux_arm64.tar.gz` |
| macOS (Intel / Apple silicon) | `envforge_<version>_darwin_amd64.tar.gz` / `_darwin_arm64.tar.gz` |

Check the download against `checksums.txt` from the same release, then put `envforge` somewhere on your PATH:

```sh
# Linux / macOS
sha256sum -c checksums.txt --ignore-missing          # macOS: shasum -a 256 -c checksums.txt --ignore-missing
tar -xzf envforge_*_linux_amd64.tar.gz envforge
sudo install envforge /usr/local/bin/
```

```powershell
# Windows (PowerShell): compare with the line for your archive in checksums.txt
Get-FileHash .\envforge_*_windows_amd64.zip -Algorithm SHA256
Expand-Archive .\envforge_*_windows_amd64.zip -DestinationPath $HOME\envforge
# then add $HOME\envforge to your PATH (Settings > System > About > Advanced system settings > Environment Variables)
```

Check that it works:

```sh
envforge version
envforge doctor        # Docker reachable? docker CLI and buildx? leftovers?
```

The binary has everything inside it: the service catalog, the monitoring platform's configuration, the blueprints and the web UI. Nothing else needs installing.

## Build from source

You need Go (the version in `go.mod`) and git. Node.js is **not** needed: the web UI is already built and committed.

```sh
git clone https://github.com/FabioGentili99/envforge
cd envforge
go build -o bin/envforge ./cmd/envforge      # on Windows: -o bin/envforge.exe
```

`make build` also stamps the version from git. See [CONTRIBUTING.md](../../CONTRIBUTING.md) for the rest of the development setup.

## Editor support

`envforge schema` prints the JSON Schema of `envforge.yaml`. Specs created by `envforge init` already point to it on their first line. With the [YAML extension](https://marketplace.visualstudio.com/items?itemName=redhat.vscode-yaml), VS Code then gives completion and validation as you type.

## Shell completion

```sh
envforge completion bash > /etc/bash_completion.d/envforge     # or zsh, fish, powershell
```

## Uninstall

Remove anything still running: `envforge list` shows it, and `envforge down --env <name> --volumes` and `envforge platform down --volumes` remove it. Then delete the binary and `~/.envforge`.
