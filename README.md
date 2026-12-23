# <img src="src/web/logo.svg" width="32" height="32" alt=""> NetDesk 网络运维工具箱

**Windows 和 macOS 上的网络巡检、故障排查与拓扑绘制工具。** 用一份设备清单持续检查主机和服务，在工作台点开异常目标，再用抓包问诊核对连接卡在哪一步。台账、历史和拓扑保存在本机，离线问诊无需配置模型。

**GitHub 下载 1.10.3**　[Windows x64](https://github.com/llenvleft/NetDesk/releases/download/v1.10.3/NetDesk-1.10.3-Windows-x64.zip)　·　[macOS Apple 芯片](https://github.com/llenvleft/NetDesk/releases/download/v1.10.3/NetDesk-1.10.3-macOS-arm64.zip)　·　[全部文件与发布说明](https://github.com/llenvleft/NetDesk/releases/tag/v1.10.3)

**1.10.3 抓包明细**　抓包明细可逐包追踪 TCP 三次握手与四次挥手，点击包号查看头部字段和耗时。关闭自动滚动即可固定列表，后台继续抓包。[查看界面](docs/gallery.md#抓包问诊) · [示例 PCAP](示例/TCP握手与挥手示例.pcap)

**1.10.3 共享权限**　HTTP、FTP、TFTP 共享可在运行中切换只读、仅上传和读写，覆盖同名文件需单独开启。[查看权限设置与网页上传](docs/gallery.md#文件共享权限)

**1.10.3 文件传输与客户端记录**　SSH 支持拖放文件、选择上传和 SFTP 下载。SSH、串口和 Telnet 可独立切换 32 种编码。本地服务可按地址检索实时客户端及历史记录。抓包分析支持按方向、IP、网段、协议和端口生成 BPF 条件，并提供语法检查和 12 个示例。[查看新版界面](docs/gallery.md#文件传输与客户端记录) · [从源码构建](docs/BUILD.md)

**1.10.2 远程连接与终端库**　从设备台账批量导入 SSH、串口 Console、Telnet 和远程桌面配置，按地区、机房或用途建立多级分组。每个终端可独立命名，SSH、串口和 Telnet 可在连接中切换编码。双击标签可改名，点击「保存终端」可保留设置、账号和加密密码。终端支持选区复制和多行粘贴确认，RDP 可按主机开启剪贴板共享。[使用说明](docs/使用说明.md#远程连接) · [查看界面](docs/gallery.md#远程连接)

**1.10.2 动态节点更新**　在「网速测试 → 更换测速节点」中手动同步 NetDesk 和 LibreSpeed 目录，也可开启每日自动更新。[操作说明](docs/使用说明.md#动态更新测速节点) · [界面预览](docs/images/node-update.png)

[界面图集](docs/gallery.md) · [使用说明](docs/使用说明.md) · [模型与诊断 API](docs/模型与诊断API.md) · [从源码构建](docs/BUILD.md) · [浏览源码](src/) · [使用许可](LICENSE)

![NetDesk 工作台，48 个监测目标、16 条服务记录，批量 Ping、端口测试、链路监控与 Syslog 同时运行](docs/images/home.png)

*界面截图来自 macOS 版。设备、任务和测速数值为演示数据，问诊结果来自随附的合成 PCAP。*

## 下载与运行

| 平台 | 启动方式 | 验证与依赖 |
| --- | --- | --- |
| Windows x64 | 解压后运行 `NetDesk.exe` | 需要 [WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)，实时抓包另需 [Npcap](https://npcap.com/#download)。EXE 未签名。 |
| macOS 12.3+ · arm64 | 解压后打开 `NetDesk.app` | 已在 Apple 芯片 Mac 上验证。使用临时签名，未经 Apple 公证。实时抓包需要 BPF 读取权限。 |

Windows 实测反馈来自旧版，1.10.3 的新增功能尚未在 Windows 实机验证，请按实际部署环境核对兼容性。两个平台都可以直接导入示例 PCAP，无需抓包驱动。

升级前请从系统托盘或菜单栏退出旧版。可用 [SHA-256 清单](https://github.com/llenvleft/NetDesk/releases/download/v1.10.3/SHA256SUMS.txt) 校验文件。也可下载 [1.10.3 源码包](https://github.com/llenvleft/NetDesk/releases/download/v1.10.3/NetDesk-1.10.3-source.zip)。

## 从工作台找到异常设备

导入 [Excel 模板](示例/设备清单.xlsx) 或 [TXT 模板](示例/设备清单.txt)，按分组、勾选项或全部记录启动测试。也可以直接输入一个 IPv4 地址或域名。单个任务和批量任务均支持单次测试、持续监测和暂停。关闭窗口后，监测可在托盘或菜单栏继续运行。

| 批量 Ping | TCP 与 UDP 端口测试 |
| --- | --- |
| [![仅看异常，查看会议室 AP 的超时次数和丢包率](docs/images/ping.png)](docs/images/ping.png) | [![同一份清单检查 DNS 响应与应用网关 TCP 连接](docs/images/ports.png)](docs/images/ports.png) |
| 勾选「仅看异常」，对比平均延迟、丢包率和连续失败次数。 | 同时检查 TCP 和 UDP，核对域名本轮解析到的 IPv4。UDP 无响应时还需结合服务行为判断。 |

点击工作台的「异常 / 未响应」可[查看跨任务的异常列表](docs/gallery.md#工作台与异常列表)，再点击目标返回对应测试。历史记录支持按时间回查，测试结果可导出 Excel。

## 用示例抓包排查一次连接超时

1. 打开「抓包分析 → 导入 PCAP」，选择[间歇性建连失败示例.pcap](示例/间歇性建连失败示例.pcap)。
2. 保持「离线分析」，输入 **TCP 8443 端口偶尔连不上，哪些连接没有完成握手？**
3. 展开未完成握手的列表，核对首包 `#3` 和 `#6`。4 次建连中有 2 次完成握手，另 2 次在抓包点未见匹配应答。仅凭这一处抓包无法推算线路丢包率。

![离线问诊列出重复 SYN、未完成握手的连接、对应包号和下一步检查建议](docs/images/diagnosis.png)

也可以导入 [DNS 故障示例](示例/离线分析示例.pcap)，询问“DNS 查询为什么失败？”。需要进一步解读时，可选择本机 Ollama 或兼容的本地、在线模型。通过[本机诊断 API](docs/模型与诊断API.md) 还能提交 PCAP 并获取 JSON 报告。

## 测量网速与规划地址

| 公网测速与内网互测 | 子网计算与 VLAN 规划 |
| --- | --- |
| [![智能选点测速的上传下载曲线、延迟、抖动与示例公网 IP](docs/images/speed.png)](docs/images/speed.png) | [![办公、生产、访客、管理四个区域的 VLAN 分配表](docs/images/vlan.png)](docs/images/vlan.png) |
| 智能选点、手选或自定义节点，查看上下行曲线、延迟、抖动和出口 IP。两台电脑可用配对码互测。 | 填写母网段和各区设备数，预留网关后生成地址分配表。支持 IPv4 / IPv6 路由汇总与 IPv4 反掩码计算。 |

## 画出设备、接口和网络分区

在「网络拓扑 → 导入图纸」中打开[自定义形状拓扑](示例/自定义形状拓扑.json)。点击区域边框即可调整名称、颜色和顶点。点击链路可分别标注两端的接口、IP 和备注，中间显示用途或带宽。导出 PNG 方便查看，导出 JSON 可以继续编辑。

![自定义多边形框选核心服务区，椭圆标记办公区，链路显示接口与带宽](docs/images/topology.png)

内置防火墙、网闸、堡垒机、WAF 等设备图标。可以导入图片，也可从 PPT / PPTX 中提取支持的图标。[查看图标库与链路编辑示例](docs/gallery.md#拓扑图与接口标注)

## 更多运维工具

| 场景 | 工具 |
| --- | --- |
| 远程连接 | 多会话、终端命名与多级分组、台账导入、SSH 密码或私钥登录、串口 Console、Telnet、RDP 客户端与配置导出、macOS 屏幕共享 |
| 网络巡检 | 本机网卡与地址分类、Wi-Fi 信道分析、网卡流量、链路时延与中断恢复、IP 冲突检测 |
| 访问排障 | 路由追踪、多 DNS 对比、网站响应、HTTPS 证书检查、ARP 表、网络连接 |
| 临时服务 | HTTP、FTP、TFTP 文件共享与读写权限，Syslog 日志接收，DHCP 与 RADIUS 实验服务，按客户端 IP 限制访问 |
| 系统维护 | Linux 命令速查、本机防火墙规则管理、历史数据分级保留和清理 |

[浏览诊断工具界面](docs/gallery.md#诊断工具) · [导入模板与示例](示例/) · [查看全部操作说明](docs/使用说明.md)

仅在有权管理或明确获授权的网络中使用。使用在线模型前请核对请求预览，避免发送敏感内容。仅在没有其他 DHCP 服务的隔离实验网中启用 DHCP。

## 使用许可

**源码公开，个人非商业自用及组织内部自用免费。** 企业、政府机关、学校等组织可以内部部署、修改和使用，包括员工为本单位开展日常网络运维。禁止收费运维、商业项目、销售、转售及其他商业化行为，修改版同样适用。

**Free for personal non-commercial use and internal use by companies, government agencies, schools and other organizations.** Paid maintenance for others, commercial projects, resale and other commercialization are prohibited, including for modified versions.

允许按 GitHub 服务条款查看和 Fork 仓库。完整条款见[个人及组织内部使用许可 1.1](LICENSE)和[第三方声明](THIRD-PARTY.txt)。
