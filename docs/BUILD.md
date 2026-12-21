# 构建 NetDesk

[返回项目主页](../README.md) · [源代码](../src/) · [第三方声明](../THIRD-PARTY.txt)

使用 Go 1.24.5 或兼容版本。Go 模块、前端资源和平台构建脚本都在 `src/`。在仓库根目录打开终端，按平台执行以下命令。首次构建需要下载 Go 模块，前端随程序嵌入，无需安装 Node.js。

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

## 资源与依赖

- `src/web/` 存放前端页面、图标和样式。`src/diag/` 包含诊断与抓包模块。
- `src/nodes.json` 和 `src/ustc.js` 随应用嵌入。构建时请保留这两个文件。
- `src/packaging/` 提供图标和平台配置。仓库包含 Windows 编译所需的 `desk_windows_amd64.syso`。仅在改动图标或清单后，才需要进入 `src/` 重新生成该文件。

```sh
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico packaging/desk.ico -manifest packaging/app.manifest -o desk_windows_amd64.syso
```

内部部署或分发时请保留[使用许可](../LICENSE)及第三方声明。
