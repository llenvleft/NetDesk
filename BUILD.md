# NetDesk 源码与构建

使用 Go 1.24.5 或兼容版本。依赖固定在 go.mod 和 go.sum，首次构建需要可用的 Go 模块下载源。前端资源在 web/ 下，由 Go 嵌入二进制，无需安装 Node.js。

## macOS

在 Apple 芯片 Mac 安装 Xcode 命令行工具。于源码目录执行以下命令。

```sh
go mod download
go test ./...
go vet ./...
bash build.sh
```

构建脚本输出 dist/NetDesk.app 和 dist/NetDesk.exe。Mac 抓包依赖系统 libpcap 和 BPF 权限，Windows 版本运行时使用 Npcap。Mac 构建采用临时签名，分发给多台设备前建议另行签名及公证。

## Windows

在 x64 Windows 安装 Go，运行 build-windows.cmd。或在 Mac 源码目录执行以下命令。

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-H windowsgui -s -w" -o NetDesk.exe .
```

Windows 图标与清单在 desk_windows_amd64.syso 中。如更新 packaging/ 下的 ico 或 manifest，可运行以下命令重新生成。

```sh
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico packaging/desk.ico -manifest packaging/app.manifest -o desk_windows_amd64.syso
```

## 模块与验证

main.go 管理本地会话及权限边界。desktop_*、native_darwin.m 管理托盘和窗口。inventory.go 处理导入导出，targets.go 负责目标校验和系统 DNS 解析。live_speed.go、web/meter.js 和 web/meter.css 实现单节点实时仪表盘。monitor.go、ping_* 和 store.go 管理检查和历史。tools.go 和 speed.go 提供诊断和测速。carriers.go 负责出口识别，speed_nodes.go 和 web/node-picker.js 负责选点与自定义节点。nodes.json 随程序嵌入，更新时核对 HTTPS 域名、归属、接口和节点 ID，再运行目录测试。speed_nodes_test.go 核对排序、持久化、节点边界和回环传输。目录内 Extra=true 的节点限手动选用，新增时需核对 HTTPS 双向样本与来源。中科大只检测官网可达性，手动网站入口由 /speed-site 的固定名单控制。ustc.go、ustc.js 及各平台的独立测速窗口负责中科大官网测速。ustc.js 通过 go:embed 编入应用，读取官网完成后的四项结果。diag/ 负责本机工具及 PCAP，web/ 包含所有中文界面。

go test ./... 使用合成数据、临时数据库和本机回环服务，回环测速需要 TCP 49771 端口空闲。go test -short -race ./... 可在 Mac 上检查竞态。Windows 跨编译不能代替 Windows 运行测试。NETDESK_DATA 可将测试数据库重定向至独立目录。NETDESK_TEST=1 只启动本机界面服务供开发调试，输出包含当前会话令牌的私有地址，请勿分享。

查看 THIRD-PARTY.txt 获取第三方组件许可。Npcap 及 WebView2 Runtime 需另行安装，未包含在分发包中。

## 抓包问诊

diag/capture.go 在读入时解码并分开管理包头与原始缓存。diag/question.go 管理问答范围和抓包版本校验，diag/survey.go 关联握手与异常，diag/ollama.go 提供可选本机解释。web/consult.js 管理对话与证据定位。diag/consult_test.go 使用内存模拟模型接口和合成 PCAP，不需要下载权重或连接公网。

## 模型接入及本机接口

diag/provider.go 负责通用对话协议，diag/modelhub.go 管理配置、会话内密钥及限时预览。web/providers.js 维护两类 API 的设置与确认。diagnostic_api.go 负责本机 REST 鉴权和并发限制，diag/upload.go 只解析请求自带的抓包。diagnose.py 是 Python 3 标准库客户端，使用方法见《模型与诊断API.md》。

运行 go test ./... 会测试配置存储、独立令牌、预览一致性、地址替换、模拟 OpenAI 兼容和 Anthropic 对话，不需要外部密钥。模型预设更新后请核对路径和协议，避免将密钥或抓包样本加入源码。

## 1.9 运维功能

planning.go 负责 IP 分类、精确前缀汇总、掩码换算和 VLSM。operations.go 注册受会话保护的接口并管理清理、巡检和链路采样。services.go、auth_lease.go 和 dhcp_pool.go 实现临时服务及租约管理，RADIUS 使用 layeh.com/radius。wireless.go 解析 Windows 无线信息，Mac 端链接 CoreWLAN 和 CoreLocation。平台专用文件实现防火墙授权操作。

operations_test.go 和 dhcp_pool_test.go 使用模拟 DHCP 报文、回环 RADIUS 和临时数据库，不修改防火墙。请勿在有生产客户端的环境测试 DHCP。版本资源由 packaging/Info.plist 和 packaging/app.manifest 管理。更新 Windows 资源后执行以下命令。

```sh
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico packaging/desk.ico -manifest packaging/app.manifest -o desk_windows_amd64.syso
```

## 1.9.1 工作台

web/dashboard.js 生成活动列表和最新结果视图，web/app.js 负责台账分组、任务定位及工作台预览期间的页面保留。Ping 和端口任务沿用增量结果缓存。operations.go 的 /workbench 在原有会话校验后仅提供后台任务摘要，不发送本地服务日志、文件路径、共享密钥和测速配对码。TestWorkbench 检查接口鉴权、运行状态和停止后的列表。

## 1.9.2 文件共享与历史清理

sharing.go 包含只读根目录访问和 HTTP 目录索引。ftp.go 负责 FTP 被动端口和客户端会话。services.go 处理启停、TFTP 及其他 UDP 服务。service_firewall.go 生成、校验并跟踪自动防火墙规则，系统选择器和授权调用由 desktop_darwin.go 与 desktop_windows.go 提供。store.go 中的 clearHistory 独立处理按条件删除历史。自 1.9.3 起，窗口和导航栏使用系统原生滚动条。

sharing_test.go 通过注入模拟授权函数验证规则生命周期，测试中不需要管理员授权。真实文件传输测试应使用独立临时目录和回环地址。

## 1.9.6 网络拓扑

web/topology.js 负责画布交互和保存队列，web/topology-model.js 校验导入图纸并生成 SVG 画面与 PNG，web/topology-art.js 包含 32 个内置图标。自定义图标经浏览器图片解码后只保存 PNG。为兼容 WebKit，导出时在画布上单独合成自定义位图。topology.go 通过受会话保护的 /topology 接口读写 SQLite 的 topology-v1 条目。TestTopologyWorkspace 检查鉴权、保存、读取和清理范围。


### 演示文稿图标提取

topology_ppt.go 在 /topology?op=powerpoint 接收二进制文件。使用 archive/zip 读取 PPTX 的幻灯片、内部图片关系和媒体，用 mscfb 读取旧版 PPT 的 Pictures 流。web/topology-ppt.js 在离屏画布上渲染支持的 DrawingML 图形。预览由 web/topology.js 负责，确认后仅将图标名称、ID 和静态 PNG 写入原图标库。运行 go test -run 'TestPowerPoint|TestTopology' . 检查解析、鉴权、异常输入和存储。

### 1.10.0 拓扑自定义区域

每张图纸的 zones 数组保存名称、六位十六进制颜色和成员设备索引。旧图纸缺少该字段时使用空数组。web/topology.js 负责框选、调整归属和移动，删除节点时同时更新链路和区域的设备索引。web/topology-model.js 在导入时校验区域，根据成员位置计算画布及 PNG 边界。可选用 Node.js 22.7 或以上版本运行 node --test topology_zones_test.mjs 检查兼容性、成员校验、渲染和边界。

### 1.10.1 拓扑区域形状

zones 的 shape 选填 round、rect、ellipse 或 polygon，省略时沿用圆角矩形。仅 polygon 保存 points 画布坐标。web/topology-shapes.js 负责多边形相交检测、包含关系和 SVG 几何属性。编辑中的草稿与图纸撤销记录独立。点击完成后才会替换现有轮廓和成员。运行 node --test topology_zones_test.mjs 检查导入与渲染。
