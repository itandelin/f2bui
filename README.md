# f2bui

f2bui is a local Web UI for managing fail2ban on one Linux server.

## Install From GitHub

The intended user path does not require Go, make, or source checkout. Install the latest GitHub Release binary and register it as a local service:

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh
```

The installer detects `linux/amd64` or `linux/arm64`, downloads the matching release binary, installs it to `/usr/local/bin/f2bui`, creates `/var/lib/f2bui`, and starts a systemd or OpenRC service when available.

After installation, the script prints a one-time Initialization Token. Open the local UI and create the first administrator:

```text
http://127.0.0.1:7845/
```

For a pinned version:

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh -s -- --version v0.1.0
```

## Run A Release Binary Manually

If you do not want to install a host service, download the binary from GitHub Releases and run it directly:

```sh
curl -fL https://github.com/itandelin/f2bui/releases/latest/download/f2bui-linux-amd64 -o f2bui
chmod +x f2bui
F2BUI_STATE_DIR=$PWD/.f2bui-state ./f2bui serve -listen 127.0.0.1:7845
```

In another shell, generate the first setup token:

```sh
F2BUI_STATE_DIR=$PWD/.f2bui-state ./f2bui init-token
```

Use the `linux-arm64` asset on ARM servers.

## Installer Options

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh -s -- --help
```

Common options:

- `--version v0.1.0`: install a specific release tag.
- `--listen 127.0.0.1:17845`: choose a different local listener.
- `--state-dir /var/lib/f2bui`: choose where runtime state is stored.
- `--no-service`: install the binary only and print the command to run it.
- `--dry-run`: show the install plan without changing the host.

f2bui listens on localhost by default. Put your own reverse proxy in front of it if you need TLS or external access.

