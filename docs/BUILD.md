# 构建 NetDesk

[返回项目主页](../README.md) · [源代码](../src/) · [第三方声明](../THIRD-PARTY.txt)

使用 Go 1.25 或以上版本，本次构建使用 Go 1.26.12。SSH 文件传输使用 `github.com/pkg/sftp`。Go 模块、前端资源和平台构建脚本都在 `src/`。在仓库根目录打开终端，按平台执行以下命令。首次构建需要下载 Go 模块，前端随程序嵌入，无需安装 Node.js。

## Windows x64

在命令提示符中运行以下命令。

```bat
cd src
go mod download
build-windows.cmd
```

生成 `src\dist\NetDesk.exe`。运行时需要 [WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)，实时抓包另需 [Npcap](https://npcap.com/#download)。

## macOS Apple 芯片

安装 Xcode 命令行工具后运行以下命令。

```sh
cd src
go mod download
bash build.sh
```

脚本生成 `src/dist/NetDesk.app` 和 `src/dist/NetDesk.exe`。Mac 应用采用临时签名，实时抓包需要系统 libpcap 和 BPF 读取权限。

## 抓包明细

`src/diag/stages.go` 在每次读取状态时分析原始缓存对应的包头，`src/web/packet-list.js` 负责筛选、步骤定位和自动滚动。构建后可导入 `示例/TCP握手与挥手示例.pcap` 离线检查。

## 文件服务

`src/sharing.go` 处理共享范围和读取。`src/share_write.go` 统一管理运行中的权限和文件写入，`src/share_http.go`、`src/ftp.go` 和 `src/share_tftp.go` 分别处理各协议上传。新增文件使用同目录硬链接以避免同名覆盖。验证时建议在 APFS 或 NTFS 的临时目录中进行，绑定 127.0.0.1。

## 资源与依赖

- macOS 通过 Security.framework 访问登录钥匙串，Windows 使用系统 DPAPI 保护已保存的终端密码。无需额外安装凭据管理软件。

- SSH 与串口分别使用 `golang.org/x/crypto/ssh` 和 `go.bug.st/serial`。Telnet 使用标准库 TCP 连接，内置终端通过 `golang.org/x/net/websocket` 和本机界面交换数据。`src/web/` 中的 xterm.js 6.0.0、样式和 addon-fit 0.11.0 随程序嵌入，使用终端无需访问 CDN。RDP 会调用本机客户端，Mac 需另装 Microsoft Windows App。

- `src/web/` 存放前端页面、图标和样式。`src/diag/` 包含诊断与抓包模块。
- `src/nodes.json` 和 `src/ustc.js` 随应用嵌入。构建时请保留这两个文件。
- `src/packaging/` 提供图标和平台配置。仓库包含 Windows 编译所需的 `desk_windows_amd64.syso`。仅在改动图标或清单后，才需要进入 `src/` 重新生成该文件。

```sh
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico packaging/desk.ico -manifest packaging/app.manifest -o desk_windows_amd64.syso
```

内部部署或分发时请保留[使用许可](../LICENSE)及第三方声明。
