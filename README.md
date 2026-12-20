# NetDesk 网络运维工具箱

用一张拓扑图记录家庭网络，在同一个桌面应用中检查连通性、测量网速、分析抓包。支持 Apple 芯片 Mac 和 Windows x64。

> **源码公开，个人非商业自用及组织内部自用免费。** 企业、政府机关、学校等组织可在内部部署、修改和使用，包括员工为本单位开展日常网络运维。禁止收费运维、商业项目、销售或其他商业化行为，修改版同样适用。 详见 [个人及组织内部使用许可](LICENSE)。
>
> **Free for personal non-commercial use and internal use by companies, government agencies, schools and other organizations.** Paid maintenance for others, commercial projects, resale and other commercialization are prohibited, including for modified versions.

[下载试用版](https://github.com/llenvleft/NetDesk/releases/tag/v1.10.1) · [使用说明](使用说明.md) · [从源码构建](BUILD.md) · [模型与诊断 API](模型与诊断API.md) · [验证记录](验证记录.md)

![NetDesk 拓扑编辑器中的自定义多边形和椭圆分区](示例/区域形状.png)

## 下载 1.10.1

| 平台 | 下载 | 使用前须知 |
| --- | --- | --- |
| Windows x64 | [Windows 压缩包](https://github.com/llenvleft/NetDesk/releases/download/v1.10.1/NetDesk-1.10.1-Windows-x64.zip) | 解压后运行 `NetDesk.exe`。需要 [WebView2](https://developer.microsoft.com/microsoft-edge/webview2/)，实时抓包另需 [Npcap](https://npcap.com/)。程序未签名，尚未在 Windows 实机验证。 |
| macOS arm64 | [Mac 压缩包](https://github.com/llenvleft/NetDesk/releases/download/v1.10.1/NetDesk-1.10.1-macOS-arm64.zip) | 解压后打开 `NetDesk.app`。面向 macOS 12.3 及以上，已在 Apple 芯片 Mac 上验证，临时签名，未经 Apple 公证。 |
| 源码 | [含许可和示例的源码包](https://github.com/llenvleft/NetDesk/releases/download/v1.10.1/NetDesk-1.10.1-source.zip) | 使用 Go 构建，前端资源嵌入程序。 |

升级前请从菜单栏或托盘退出旧版。可用 [SHA-256 清单](https://github.com/llenvleft/NetDesk/releases/download/v1.10.1/SHA256SUMS.txt) 校验下载文件。

## 先用示例试一遍

- **绘制拓扑**　在「网络拓扑 → 导入图纸」打开 [自定义形状拓扑.json](示例/自定义形状拓扑.json)。点击区域边框，再点「编辑顶点」修改分区。导出 JSON 可以继续编辑，导出 PNG 方便查看。
- **分析抓包**　在「抓包分析」导入 [离线分析示例.pcap](示例/离线分析示例.pcap)，输入“DNS 查询为什么失败？”。示例使用合成报文，无需访问真实设备或连接在线模型。
- **检查连通性**　参照 [Excel 清单](示例/设备清单.xlsx) 或 [文本清单](示例/设备清单.txt) 填写自己的设备地址。Ping 和端口测试支持单次运行及持续监测。

## 其他功能

| 工具 | 用途 |
| --- | --- |
| 工作台与监测 | 查看任务、历史、网卡流量和链路状态 |
| 地址规划 | 计算子网、反掩码、IPv4 与 IPv6 路由汇总，按地址需求划分 VLAN |
| 测速与诊断 | 测试公网与内网速度，查询 DNS、本机网卡和 Wi-Fi 信息 |
| 图标与链路 | 从图片或 PowerPoint 提取图标，标注接口、IP、用途和带宽 |
| 本地服务 | 在隔离的实验环境中临时启动 HTTP、FTP、TFTP、Syslog、DHCP 和 RADIUS |

## 数据和使用边界

仅在有权管理或获得明确授权的网络中使用。抓包问诊默认离线。选用外部模型前请检查请求预览，避免在问题中写入敏感信息。仅在没有其他 DHCP 服务的隔离实验网中启用 DHCP。

本项目使用自定义的[个人及组织内部使用许可](LICENSE)。允许按 GitHub 服务条款查看和 Fork 仓库。第三方组件按各自许可提供，详见 [第三方声明](THIRD-PARTY.txt)。
