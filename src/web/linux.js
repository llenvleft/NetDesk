import { $, esc, opt, table, toast } from "./lib.js";
const list = `网络|ip -br addr|列出接口和 IP 地址
网络|ip route show|显示路由表及默认网关
网络|ip route get 192.168.1.10|查看到指定地址的路由选择
网络|ip neigh show|显示 ARP 和 IPv6 邻居表
网络|ip -s link|查看接口统计、丢包与错误
网络|ss -lntup|查看监听中的 TCP、UDP 端口和进程
网络|ss -s|汇总套接字状态
网络|ping -c 4 127.0.0.1|发送四次 ICMP 测试
网络|tracepath example.com|查看路径与 MTU
网络|dig example.com A|查询域名 IPv4 记录
网络|resolvectl status|查看 DNS 与解析配置
网络|curl -I https://example.com|读取 HTTP 响应头
网络|ethtool eth0|查看速率、双工和物理链路
网络|nmcli device status|查看网络设备的连接状态
网络|hostname -I|列出本机 IP
系统|uname -a|显示内核及系统架构
系统|cat /etc/os-release|查看发行版版本
系统|uptime|开机时长与平均负载
系统|timedatectl status|时区与时间同步状态
系统|lscpu|列出处理器规格
系统|lsblk -f|显示块设备与文件系统
系统|who|列出当前登录会话
系统|id|查看用户和组
资源|free -h|显示内存与交换区使用情况
资源|df -hT|查看文件系统类型和剩余容量
资源|df -i|查看 inode 使用率
资源|du -sh /var/log|统计日志目录大小
资源|top|动态查看进程和资源占用
资源|ps aux --sort=-%cpu|按 CPU 占用排序进程
资源|vmstat 1 5|每秒采样系统资源，共五次
资源|iostat -xz 1 3|查看磁盘 I/O 延迟及负载
资源|lsof -i :443|定位使用指定端口的进程
服务与日志|systemctl status nginx|查看服务状态
服务与日志|systemctl --failed|查找失败的系统服务
服务与日志|journalctl -u nginx -n 100|查看指定服务最近一百条日志
服务与日志|journalctl -p err -b|查看本次启动后的错误
服务与日志|dmesg -T|查看内核消息
服务与日志|tail -f /var/log/syslog|持续读取日志末尾
服务与日志|grep -in error app.log|忽略大小写查找错误及行号
服务与日志|docker ps|查看运行中的容器
服务与日志|docker logs --tail 100 web|显示容器最近日志
文件|pwd|显示当前目录
文件|ls -lah|查看隐藏文件、权限和大小
文件|find /var/log -name "*.log"|按名称查找文件
文件|stat app.log|查看文件属性和时间戳
文件|head -n 20 app.log|显示文件前二十行
文件|less app.log|分页阅读文件，按 q 退出
文件|wc -l app.log|统计行数
文件|tar -tf archive.tar|查看归档内容
文件|man ip|查询命令手册`
  .split("\n")
  .map((r) => r.split("|"));
export function linux(el) {
  el.innerHTML = `<div class="card stack"><div class="row"><input id="linuxQ" class="grow" type="search" placeholder="查命令或用途，例如 端口、路由、日志"><select id="linuxCat">${["全部分类", ...new Set(list.map((r) => r[0]))].map((k) => opt(k)).join("")}</select><small id="linuxCount"></small></div><p class="note">离线速查。示例不会自动执行，使用前请替换网卡、文件和目标。部分工具需另外安装或提升权限。</p></div><div class="card pad0" id="linuxList"></div>`;
  const box = $("#linuxList");
  function draw() {
    const q = $("#linuxQ").value.trim().toLowerCase(),
      cat = $("#linuxCat").value;
    const rows = list.filter(
      (r) =>
        (cat === "全部分类" || cat === r[0]) &&
        r.join(" ").toLowerCase().includes(q),
    );
    $("#linuxCount").textContent = rows.length + " 条";
    box.innerHTML = table(
      ["分类", "示例", "用途", ""],
      rows
        .map(
          ([c, k, d]) =>
            `<tr><td>${c}</td><td><code>${esc(k)}</code></td><td>${esc(d)}</td><td><button data-copy="${esc(k)}">复制</button></td></tr>`,
        )
        .join(""),
      "未找到匹配的命令",
    );
  }
  $("#linuxQ").oninput = $("#linuxCat").onchange = draw;
  box.onclick = async (e) => {
    const line = e.target.dataset.copy;
    if (!line) return;
    try {
      await navigator.clipboard.writeText(line);
      toast("已复制命令");
    } catch {
      const r = document.createRange();
      r.selectNodeContents(e.target.closest("tr").querySelector("code"));
      getSelection().removeAllRanges();
      getSelection().addRange(r);
      toast(
        document.execCommand("copy")
          ? "已复制命令"
          : "已选中，请使用系统复制快捷键",
      );
    }
  };
  draw();
}
