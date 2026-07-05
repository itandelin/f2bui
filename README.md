# f2bui

f2bui 是一个安装在本机服务器上的 fail2ban Web 管理界面，用来查看和操作当前服务器上的 fail2ban 状态、封禁记录、日志、报表、通知和基础设置。

## 从 GitHub 一键安装

普通用户不需要安装 Go、make，也不需要拉取源码。直接运行安装脚本即可下载 GitHub Release 里已经构建好的二进制文件，并注册为本机服务：

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh
```

安装脚本会自动识别 `linux/amd64` 或 `linux/arm64`，下载对应的 release 二进制文件，安装到 `/usr/local/bin/f2bui`，创建 `/var/lib/f2bui`，并在可用时自动注册并启动 systemd 或 OpenRC 服务。安装后的服务默认监听 `0.0.0.0:7845`，也就是允许通过服务器自己的 IP 或域名访问。

安装完成后，脚本会打印一次性初始化令牌。打开本机界面，用该令牌创建第一个管理员账号：

```text
http://服务器地址:7845/
```

安装指定版本：

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh -s -- --version v0.1.0
```

## 自动发布 Release

仓库推送到 GitHub 后，GitHub Actions 会自动生成安装脚本使用的 Release 资产：

- 推送 `main` 分支：自动构建并更新 `latest` Release，安装脚本默认会下载这个 Release。
- 推送 `v*` 标签，例如 `v0.1.0`：自动创建或更新对应版本的 GitHub Release。

每个 Release 都会包含：

- `f2bui-linux-amd64`
- `f2bui-linux-arm64`
- `checksums.txt`

## 手动运行 Release 二进制

如果不想安装为系统服务，也可以直接从 GitHub Releases 下载二进制文件运行：

```sh
curl -fL https://github.com/itandelin/f2bui/releases/latest/download/f2bui-linux-amd64 -o f2bui
chmod +x f2bui
F2BUI_STATE_DIR=$PWD/.f2bui-state ./f2bui serve -listen 0.0.0.0:7845
```

另开一个终端生成首次初始化令牌：

```sh
F2BUI_STATE_DIR=$PWD/.f2bui-state ./f2bui init-token
```

ARM 服务器请下载 `f2bui-linux-arm64`。

## 安装脚本选项

查看安装脚本帮助：

```sh
curl -fsSL https://raw.githubusercontent.com/itandelin/f2bui/main/install.sh | sudo sh -s -- --help
```

常用选项：

- `--version v0.1.0`：安装指定 release 版本。
- `--listen 127.0.0.1:17845`：只监听本机地址，适合放在反向代理后面。
- `--listen 0.0.0.0:17845`：监听所有网卡，适合直接用 `http://服务器地址:17845/` 访问。
- `--state-dir /var/lib/f2bui`：指定运行状态目录。
- `--no-service`：只安装二进制文件，不注册系统服务。
- `--dry-run`：只显示安装计划，不修改当前服务器。

安装脚本默认允许从服务器网卡访问 f2bui。如果服务器暴露在公网，建议配合防火墙、反向代理和 TLS 使用。
