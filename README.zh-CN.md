<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.svg">
    <img src="assets/brand/logo.svg" alt="mammoth logo" width="140">
  </picture>
</p>

# Mammoth

[![ci](https://github.com/3th1nk/mammoth/actions/workflows/ci.yml/badge.svg)](https://github.com/3th1nk/mammoth/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/3th1nk/mammoth)](https://github.com/3th1nk/mammoth/releases)
[![license](https://img.shields.io/github/license/3th1nk/mammoth)](LICENSE)

> 自包含的裸金属服务器生命周期引擎——装机之外,一路管到验收、巡检、救援与退役擦除。
> 给它一个带外地址和一份凭证——或者让机器自己找上门——还你一台能跑起来的机器。

[**English**](README.md)

Mammoth 通过带外控制器(BMC)接管机器,自动盘查硬件与磁盘布局,并按声明式意图
安装/重装操作系统——同时把开关机、引导设备、虚拟介质等通用带外能力做成
一等公民 API。装机不是终点:装后验收报告、BIOS 基线与漂移巡检、boot_rescue
内存救援、decommission 退役擦除(NIST 800-88 + 证据留存)——一台机器从上架
到下架的全部动作,跑在同一条流水线与同一套 API 上。**纯后端,API-first;无内置 UI。**

- 设计文档:[docs/README.md](docs/README.md)
- API 契约(唯一事实源):[api/openapi.yaml](api/openapi.yaml)
- 状态与各版本变更:见 [Releases](https://github.com/3th1nk/mammoth/releases)
  与[路线图](docs/09-roadmap.md)。

## 为什么叫 Mammoth

英语里管"庞然大物般的苦役"叫 **a mammoth task**——给一批裸金属服务器装系统,
恰恰是运维圈公认的这种苦役。一台没有操作系统的服务器,像冰封在冻土里的猛犸;
但冰层下仍有心跳:BMC 那颗不依赖磁盘的带外芯片,整机"死"了也仍在搏动。
Mammoth 顺着这根心跳找到机器、盘点骨骼、听你声明它该成为的模样,然后独自
扛下所有重活——重打包 ISO、虚拟介质、DHCP/PXE 的二层博弈、四种安装器方言、整盘镜像直写。
你只需要给它一个地址和一份凭证,它还你一台能跑起来的机器。

**The mammoth task, tamed.**

顶部那只披着长毛的 gopher 说的也是同一件事:小个子(单二进制、自包含),干重活。

## 一图看懂

**一条流水线,三种盘查通路,两种引导载体,六条安装通路——四种安装器方言 +
alpine agent + dd 镜像直写。**

```mermaid
flowchart TD
    subgraph ON["1 · 上电注册"]
        reg["注册机器:<br/>BMC 地址 + 凭证<br/>(Redfish,IPMI 兜底)"]
        zr["零注册:未知机器 PXE<br/>引导共享探针树<br/>→ pending_machines<br/>→ claim 升格注册"]
        hl["无带外机器:<br/>bmc.protocol = none,MAC 即身份<br/>人工重启 / WoL 唤醒配合"]
    end
    subgraph INV["2 · 盘查 / 探测"]
        rf["redfish(带外)"]
        ram["ramdisk 探针(alpine):<br/>PXE 或虚拟介质"]
        ish["inband_ssh 探针"]
    end
    subgraph INS["3 · 安装 —— 一份声明式 Install Spec"]
        vm["virtual_media(默认):<br/>BMC 挂载重打包引导 ISO<br/>(NFS/HTTP 介质仓库)"]
        pxe["pxe(可选):<br/>shim → grubnet → 内核<br/>DHCP/proxyDHCP + TFTP + HTTP"]
    end
    subgraph DIA["4 · 安装通路 —— 安装器方言与直装"]
        ks["kickstart<br/>rocky · centos · kylin · UOS"]
        ai["autoinstall<br/>ubuntu 22.04 / 24.04 / 26.04"]
        ps["preseed<br/>debian 12 / 13"]
        wu["unattend<br/>windows 2019 / 2022 / 2025(UEFI)<br/>引导形态不同 ⤓ windows 通路"]
        ag["alpine agent:内存态直接写盘<br/>(最快通路 · 无带外机器的载体)"]
        dd["dd 镜像直写:镜像库引用 + CIDATA seed<br/>raw / raw.gz / raw.xz · 读回哈希验证"]
    end
    ver["5 · 校验:完成回调 + 带内 SSH<br/>探测(识别安装器)<br/>+ 装后布局快照"]
    acc["6 · 验收与巡检:装后验收报告<br/>(声明 vs 实际,证据面)<br/>BIOS 基线漂移巡检"]
    ret["7 · 退役:decommission<br/>NIST 800-88 擦除 + 证据留存<br/>boot_rescue 救援随时可入"]
    reg --> rf
    zr --> ram
    hl --> ram
    rf --> vm
    ram --> vm
    vm --> ks
    vm --> ai
    vm --> ps
    pxe --> ks
    pxe --> ai
    pxe --> ps
    vm --> ag
    pxe --> ag
    vm --> dd
    pxe --> dd
    ks --> ver
    ai --> ver
    ps --> ver
    wu --> ver
    ag --> ver
    dd --> ver
    ver --> acc
    acc --> ret
```

### Windows 通路——windows 的引导形态不同

windows 的两条通路都不走常规内核 PXE 形态:setup 搭 **wimboot**
(HTTP 喂 bootmgfw/BCD/boot.sdi/boot.wim——plain iPXE,无 shim/grub),
agent 通路是**两次引导**(第二段重新触发同一个 wimboot 载体的引导,让
`bcdboot`——而不是 Linux——写出 BCD)。

```mermaid
flowchart TD
    subgraph WS["windows 2019 / 2022 / 2025 · boot.installer"]
        st["**setup**(默认)<br/>PXE:plain iPXE → wimboot<br/>(bootmgfw · BCD · boot.sdi · boot.wim)<br/>安装源:部署层 SMB 导出<br/>vMedia:重打包 ISO + autounattend"]
        a1["**agent · 第一段**<br/>alpine agent → wimlib 直写<br/>install.wim 到 NTFS + in-wim<br/>注入 · ESP 留空"]
        a2["**agent · 第二段**<br/>二次引导 wimboot WinPE →<br/>bcdboot 原生写出 BCD"]
    end
    st --> fbt["first boot:<br/>specialize/OOBE → 完成回调"]
    a1 -->|"applied → 二次引导 PXE"| a2 --> fbt
```

### 跨网段部署 —— 一个引擎,多个网段代理

生产机房是跨网段的:引擎在管理网,每个装机网段都需要自己网线上的 PXE
第一跳。`mammoth edge` 就是这个第一跳的单二进制实现——proxyDHCP
应答、TFTP 引导链、PXE sightings 回传引擎——配置只有引擎地址一项。它
替代了逐网段手工调教的 dnsmasq(配置漂移与 kit 手工同步正是它要消灭
的故障形态)。

寻址按网段各管,两种形态可组合(混合拓扑):引擎所在网段由引擎直服
(`MAMMOTH_PXE_MODE=builtin`——proxyDHCP + 内建 DHCP 池,池预留的静态
ip= 只写本网段机器),其余每个装机网段各放一台 `edge` 第一跳。有站点
DHCP 的 edge 网段:站点继续分配地址,edge 只补 PXE 引导选项;**无站点
DHCP** 的网段,`--dhcp-pool` 让 edge 成为该段唯一地址服务——租约按引擎
清单门控(armed 装机条目 + enroll 未注册 sighting 周期同步,新分配地址
先做存活探测),陌生 MAC 保持静默。跨 VLAN 机房也可部署 DHCP relay
(ip helper),TFTP/HTTP 路由到引擎——详见 [docs/operations.md](docs/operations.md) §4.5.0。

```mermaid
flowchart LR
    subgraph L2A["引擎所在网段 —— builtin 直服(MAMMOTH_PXE_MODE=builtin)"]
        eng["mammoth 引擎<br/>api · 决策面 · 零注册 enroll<br/>DHCP 池——仅本网段 · TFTP<br/>kit + 租约清单导出"]
        mA["裸金属机器"]
    end
    subgraph L2B["装机网段 —— edge 第一跳(每网段一台)"]
        edge["edge<br/>proxyDHCP + TFTP · kit 同步<br/>无站点 DHCP 网段的 edge-pool<br/>sightings → pending_machines"]
        sdhcp["站点 DHCP(可选)<br/>存在时:地址归它"]
        mB["裸金属机器"]
    end

    eng -->|"proxyDHCP + 池租约(仅本网段)<br/>TFTP:NBP 引导链"| mA
    mA -->|"per-MAC 脚本 · 内核/initrd · 应答文件<br/>安装器 syslog :514——全部 HTTP 回引擎"| eng
    mA -.->|"未知 MAC:enroll 探针引导<br/>探针上报 → pending_machines → claim"| eng
    eng -.->|"kit 包 + 租约清单<br/>ETag 同步 · 未变零下载"| edge
    edge -->|"proxyDHCP + 清单门控池租约(armed + enroll)<br/>TFTP:NBP 引导链"| mB
    sdhcp -.->|"地址(存在时:归站点)"| mB
    mB -->|"per-MAC 脚本 · 内核/initrd · 应答文件<br/>安装器 syslog :514——全部 HTTP 回引擎"| eng
    mB -.->|"未知 MAC:enroll 探针引导<br/>探针上报 → pending_machines → claim"| eng
    edge -.->|"PXE sightings"| eng
```

部署 = 一个二进制 + 每网段代理一行(`mammoth edge --base-url …`;无站点
DHCP 的网段加 `--dhcp-pool`)。edge 网段的零注册是"两次 DISCOVER"的
节奏:第一次 sighting 进 pending_machines,下一次清单同步放行该 MAC,
第二次 DISCOVER 即得"租约+探针载荷"一体 OFFER(严格型消费 ROM 的硬要求)。
防火墙:代理放行 UDP 67/69/4011(容器内需 CAP_NET_BIND_SERVICE——镜像
非 root 运行),装机网段须可达引擎 TCP 8080。完整实施手册——含 Secure
Boot 与装机段占址注意事项——见 [docs/operations.md](docs/operations.md) §4.5.0。
### 发行版适配矩阵 —— 什么载体用什么镜像

| 发行版 | 方言 | virtual_media 镜像 | PXE 镜像 | PXE 安装源 | 真机 |
|---|---|---|---|---|---|
| rocky 9 | kickstart | minimal / DVD ISO(重打包) | 同 ISO(抽取引导文件) | HTTP 池或 NFS ISO | ✅ 双载体 |
| rocky 10 | kickstart | DVD ISO,UEFI-only 布局 | 同上 | 同上 | ✅ 真机闭环(2288H,UEFI-only) |
| centos 7 | kickstart | minimal ISO | 同 ISO | 同上 | ✅ 虚拟介质 |
| centos 8 | kickstart | DVD ISO | 同 ISO | HTTP 池或 NFS ISO | ✅ vMedia 真机闭环(2026-11-23,8.5.2111,2288H)——RHEL8 代内核 PXE 受固件 initrd 传递问题影响(装机走虚拟介质) |
| kylin V10 / V11 | kickstart | DVD ISO | 同 ISO | 同上 | ✅ V11 真机闭环 · ✅ V10 vMedia 真机闭环(netRepair v2 落地后免干预;2026-11-22 复验) |
| UOS | kickstart | DVD ISO | 同源 ISO | NFS ISO | ✅ 双通路 |
| ubuntu 22.04 / 24.04 / 26.04 | autoinstall | **live-server** ISO(casper,重打包) | **live-server** ISO(squashfs 走 NFS) | 解包 ISO 树走 NFS | ✅ 双载体 |
| debian 12 / 13 | preseed | **netinst** ISO(重打包) | **netinst** ISO(签名 HTTP 池)**+ 官方 netboot.tar.gz** + 暂存 udebs | HTTP 池(校验和完整、by-hash 回填) | ✅ 双载体 |
| windows 2019 / 2022 / 2025 | unattend | 官方原盘重打包(媒体根 autounattend + SetupComplete wimlib 注入,UDF bridge) | setup:wimboot-over-PXE(SMB 安装源)· agent:两段式直写(HTTP win 树,无 SMB) | — | ✅ 真机六阶段全绿——2019(setup + agent apply 双通路)· 2022/2025(setup,updated Oct 2026 快照媒体) |

经验法则:**netinst / minimal** = 小安装器自带软件池(PXE 友好);
**DVD** = 完全离线池;**live-server** = ubuntu 的安装器载体(casper);
**live desktop** = 不支持(内无安装器)。virtual_media 载体总是重打包
官方 ISO 并烘焙应答文件;PXE 载体抽取引导文件、把 ISO 内容当作包源。

**dd 整盘镜像直装不在此矩阵内**——它与发行版无关:任意整盘镜像(自封装
镜像、厂商认证预装镜像等)注册进镜像库(raw / raw.gz / raw.xz 三档),
CIDATA seed 承载首启配置,vMedia/PXE 双载体单遍流式写盘 + 读回哈希验证
——不经安装器、无方言,装机向导选「镜像直写(dd)」通路即可。

### 回归基线 —— 主流服务器镜像

| 家族 | 基线镜像(最新点版本) | 载体覆盖 |
|---|---|---|
| RHEL 系 | Rocky 9.x minimal ISO | virtual_media ✅ · PXE ✅ |
| Ubuntu 系 | Ubuntu 22.04.5 · 24.04.x · 26.04.1 live-server ISO | virtual_media ✅ · PXE ✅ |
| Debian 系 | Debian 12 / 13 netinst ISO | virtual_media ✅ · PXE ✅ |
| 扩展 | Rocky 10(UEFI-only)· CentOS 7(legacy)· CentOS 8 · Kylin V10/V11 · UOS | 按需 |
| Windows 系 | Windows Server 2019 / 2022 / 2025(zh-CN,updated Oct 2026 快照已验证) | PXE(wimboot + SMB 源)✅ 真机六阶段全绿——2019/2022/2025 · virtual_media 🔧(被 iBMC 6.41 固件缺陷封死,UEFI-only,Standard Core) |

每轮回归:六阶段流水线全绿 → 无人值守首启 → 装机钥匙 SSH 探测。详见
[docs/runbooks/test-baselines.md](docs/runbooks/test-baselines.md)。

## 快速开始(一体化)

前置条件:Go ≥ 1.26,Docker(用于 PostgreSQL)。

```bash
docker run -d --name mammoth-pg -e POSTGRES_USER=mammoth -e POSTGRES_PASSWORD=mammoth \
  -e POSTGRES_DB=mammoth -p 5432:5432 postgres:16-alpine

go build -o bin/mammoth ./cmd/mammoth

MAMMOTH_DATABASE_URL='postgres://mammoth:mammoth@localhost:5432/mammoth?sslmode=disable' \
MAMMOTH_API_TOKEN=devtoken \
MAMMOTH_MASTER_KEY=$(openssl rand -base64 32) \
bin/mammoth serve --mode=all
```

配置采用 12-factor 环境变量(`MAMMOTH_*`)。裸二进制部署也可用 dotenv 文件——
已存在的环境变量优先于文件条目,非法值会在启动时报错而非静默默认。完整可用的
示例见 [deploy/mammoth.env.example](deploy/mammoth.env.example)(源自真实部署,
已脱敏)——拷贝后修改其中的密钥、地址与路径即可:

```bash
cp deploy/mammoth.env.example /etc/mammoth.env   # 修改密钥/IP/路径
bin/mammoth serve --env-file /etc/mammoth.env    # 或 MAMMOTH_ENV_FILE=...
```

试一下:

```bash
TOKEN='Authorization: Bearer devtoken'
# 1. 注册一份凭证(只写;永不回显)
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"type":"bmc","name":"demo","secret":{"username":"admin","password":"..."}}' \
  localhost:8080/api/v1/credentials
# 2. 注册一台机器(protocol=fake → 内置 BMC 模拟器)
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"bmc":{"address":"fake://n1","protocol":"fake","credential_id":"cred_..."}}' \
  localhost:8080/api/v1/machines
# 3. 查看探测结果(注册即自动盘查;hardware=规格级,/layout=分区快照需带内通路)
curl -s -H "$TOKEN" localhost:8080/api/v1/machines/mch_...           # hardware / firmware / power_state
curl -s -H "$TOKEN" localhost:8080/api/v1/machines/mch_.../layout    # 最新布局快照(看 captured_at)
# 快照只表达采集时刻的事实——规划与执行间隔久了,先刷新再试算:
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"type":"discover"}' localhost:8080/api/v1/machines/mch_.../actions
# 4. 试算安装方案(只读:select 解析到哪块盘、keep 是否命中快照,不烧引导;
#    vars 按 {var:*} 替换 spec,与真实提交同一管线)
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"spec":{"image":{"distro":"rocky9"},"storage":{"disks":[{"select":{"match":{"size":"largest"}},"wipe":true}]}},"vars":{}}' \
  localhost:8080/api/v1/machines/mch_.../install-plan

# 5. 批量安装(完整 Install Spec:一份意图模板,提交期逐台解析——
#    逐台 IP/主机名走 targets[].vars,docs/04 §5.0)
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{
    "type": "install",
    "targets": {"targets": [
      {"machine_id": "mch_a", "vars": {"ip_nic1": "172.16.1.11/24", "hostname": "node-01"}},
      {"machine_id": "mch_b", "vars": {"ip_nic1": "172.16.1.12/24", "hostname": "node-02"}}]},
    "spec": {
      "image":  {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
      "storage": {"disks": [{
          "select": {"match": {"type": "nvme", "size": "largest"}},
          "wipe": true,
          "partitions": [
            {"size": "512M", "fs": "vfat", "mount": "/boot/efi", "flags": ["esp"]},
            {"size": "1G",   "fs": "xfs",  "mount": "/boot"},
            {"size": "rest", "fs": "xfs",  "mount": "/"}]}]},
      "network": [{
          "match": {"mac": "aa:bb:cc:dd:ee:01"}, "set_name": "eno1",
          "addresses": ["{var:ip_nic1}"],
          "routes": [{"to": "default", "via": "172.16.1.1"}],
          "nameservers": {"addresses": ["10.0.0.53"]}}],
      "identity": {"hostname_pattern": "{var:hostname}"},
      "access":   {"ssh_keys": ["ssh-ed25519 AAA you@host"]},
      "scripts":  [{"stage": "post_install", "content_base64": "ZWNobyBkb25lCg=="}],
      "boot":     {"strategy": "virtual_media"}
    },
    "policy": {"concurrency": 2, "on_task_failure": "continue"}
  }'
# → 202 + job_id;两台机器并发装机,单机失败不阻塞批次;缺绑定整单即拒
#   (422 SCHEMA_UNRESOLVED_VAR,点名机器+变量)
# → 不需要显式逐台名时,{index}(node-{index})依旧可用
# → root 密码缺省按任务随机,经 task.root_password 事件一次性投递
# → 数据盘保留:disks[].keep: disk|partitions + preserve(按快照分区号;
#   支持矩阵见 docs/06 §5,试算可预检 keep 是否命中)
# → bond/vlan、软件+硬件 RAID、pxe 载体等完整面见 docs/04

# 6. 开机/关机/挂载介质等通用带外动作(与安装解耦的一等公民 API)
curl -s -X POST -H "$TOKEN" -H 'Content-Type: application/json' \
  -d '{"type":"power_on"}' localhost:8080/api/v1/machines/mch_.../actions

# 7. 观察 job(事件流:SSE /api/v1/events;验收全流程:scripts/acceptance.py,
#    它扮演 fake 机器取应答文件并回报完成)
curl -s -H "$TOKEN" localhost:8080/api/v1/jobs/job_...
```

运行脚本化验收流程(含 SIGKILL → reaper → retry 证明):

```bash
MAMMOTH_FAKE_BMC_DELAY=8s bin/mammoth serve --mode=all &   # 慢速 fake BMC
python3 scripts/acceptance.py --api http://localhost:8080 --token devtoken \
  --dsn 'postgres://mammoth:mammoth@localhost:5432/mammoth?sslmode=disable'
```

## 五分钟上手——沙箱

不需要 BMC 硬件,也不需要第二台机器:`mammoth sandbox up` 把笔记本变成一个小机房——
带模拟 BMC 的虚拟机完成注册、盘查、声明式装机(真实安装 alpine,走默认的
virtual_media 载体),装完二次起盘,直接 SSH 进去。

前置条件:Go ≥ 1.26、Docker、QEMU、xorriso、curl。

```bash
brew install qemu xorriso     # linux:sudo apt-get install qemu-system-x86 qemu-utils xorriso
go build -o bin/mammoth ./cmd/mammoth
bin/mammoth sandbox up        # --nodes N(1–5,默认 3)
```

Docker 只用来跑 PostgreSQL;guest 是相互隔离的 slirp NAT——无需网桥、特权容器,
也不用 root。资源按每台 guest 约 2 GB 内存 + 1 个核估算(3 台约 6 GB;无 KVM 时
每台装机需数分钟)。装机 job 全绿之后:

```bash
ssh -i ~/.mammoth-sandbox/id_ed25519 -p 2222 root@127.0.0.1   # sandbox-node-1
bin/mammoth sandbox status    # 正在跑什么、装到哪一步
bin/mammoth sandbox down      # 全部停止;ISO 缓存与日志保留
```

端口冲突可通过环境变量调整:`MAMMOTH_SANDBOX_HTTP_PORT`、
`MAMMOTH_SANDBOX_DB_PORT`、`MAMMOTH_SANDBOX_SSH_PORT`。沙箱机器是 fake BMC
演示——真实机群通过同一套 API 与安装规格说 Redfish/IPMI。

## 让 AI 来驱动——MCP server

`mammoth mcp serve` 把同一套 API 以 MCP 工具的形式暴露在 stdio 上:注册机器、
驱动盘查、提交声明式装机、跟踪任务到终态、读取任务日志。除 `install_submit`
(会清盘重装目标机)与 `job_cancel` 外,其余工具均为只读。

```json
{
  "mcpServers": {
    "mammoth": {
      "command": "/usr/local/bin/mammoth",
      "args": ["mcp", "serve"],
      "env": {
        "MAMMOTH_API_URL": "http://127.0.0.1:8080",
        "MAMMOTH_API_TOKEN": "<token>"
      }
    }
  }
}
```

把 Claude Desktop 或 Cursor 指向上面的沙箱,然后直接说:
「列一下机器,把所有 ready 的机器都装上 Rocky 9,等任务完成」——
猛犸级的任务,一句话驯服。

## 一屏看懂架构

```mermaid
flowchart LR
    cli["client · console · MCP"]
    subgraph E["单二进制多模式:serve --mode=all|api|runner"]
        api["api · 控制面(无状态)"]
        runner["runner · 经 BMC 执行任务"]
        builder["builder · 介质与引导 kit"]
        prober["prober · 带内盘查"]
    end
    pg[("PostgreSQL · 状态 + 表队列")]
    subgraph SEG["装机网段(每 VLAN 一台 edge)"]
        edge["edge 网段代理<br/>proxyDHCP + TFTP<br/>(kit 定时同步 · sightings 回传)"]
        dhcp["站点 DHCP · 发地址<br/>(单网段形态用引擎 builtin 池)"]
    end
    bmc["BMC(Redfish 优先 / IPMI 兜底)"]
    m["被装机器"]
    media["介质仓库(NFS/HTTP 池)"]
    cli -->|"REST + SSE 事件流"| api
    api <--> pg
    runner <-->|"任务队列:至少一次投递<br/>心跳 + reaper(SKIP LOCKED)"| pg
    builder <--> pg
    prober <--> pg
    runner --> bmc
    bmc -->|"虚拟介质挂载"| m
    prober -->|"SSH 布局快照"| m
    builder -->|"重打包 ISO · external kit"| media
    media -.->|"kit 同步"| edge
    edge -->|"引导链 + 安装器日志 sink(:514)"| m
    dhcp -.->|"发地址"| m
    m -->|"spec/介质 HTTP 拉取 · 完成回调"| api
    edge -.->|"sightings"| api
```

- 引擎段直服(builtin):引擎内建 proxyDHCP + TFTP + DHCP 池直答(仅本网段、仅已登记装机任务;池预留静态 ip= 有段守卫);跨网段:每装机 VLAN 一台 `edge` 代理(同镜像单子命令),kit/租约清单自动同步、sightings 回传进 pending_machines 台账、安装器日志经 :514 汇入任务日志;无站点 DHCP 的网段 edge 加 `--dhcp-pool`(清单门控 + 存活探测)
- 状态流转与队列操作共享同一事务域;reaper 将失联任务标记为 `interrupted`(可重试)——runner 崩溃也不会让任务永久挂起;`fake` BMC 驱动用于开发与 CI
- 交付镜像:**`mammoth`(alpine + xorriso/wimlib/7z;all / runner——装机部署的实际形态**,介质组装与引导 kit 经外部命令;builder/prober 占位模式已于 v1.4.2 移除)· `mammoth-api`(distroless 静态;仅纯 api 控制面,无介质组装能力)
- 部署:`docker compose -f deploy/compose.all-in-one.yml up -d`(1×all + PG)或 `compose.faceted.yml`(1×api + N×runner);受限网络 `--build-arg RUNTIME_IMAGE=<mirror>/distroless/static-debian12:nonroot` + `GOPROXY=https://goproxy.cn,direct`

## 官方控制台

不想敲 cURL?**[mammoth-console](https://github.com/3th1nk/mammoth-console)**
是本引擎的官方 Web 控制台——零私有后端的 Vue 3 单页应用:所有能力边界由
`GET /api/v1`(capabilities)驱动,所有动作都走你刚刚用过的同一套公开 API。

机器全生命周期(注册/自动盘查/电源/健康与 SEL/擦盘,高危动作两段式确认;
BIOS 基线与漂移巡检、装后验收报告、退役证据三卡片)、
四步装机向导(install-plan 试算预览)、任务与日志实时流(SSE)、零注册入门、
事件审计与 HMAC 签名 webhook、⌘K 全局命令面板、暗色模式。`docker compose`
伴引擎部署,或 `npm run dev` 本地开发。

![Mammoth Console](https://github.com/3th1nk/mammoth-console/raw/main/docs/screenshots/machines.png)

## 开发

```bash
make build        # bin/mammoth
make test         # 单元测试(无外部服务)
make test-pg      # queue/store 契约测试套件,针对一次性 PG
make generate     # 从 api/openapi.yaml 重新生成(契约漂移会导致 CI 失败)
make acceptance   # 完整脚本化验收流程,针对本地 all-in-one
```

可观测性:JSON 日志带标准字段(`task_id` `machine_id` `job_id` `request_id` `stage`),
Prometheus 于 `/metrics`,OTel 边界埋点(默认 no-op,`MAMMOTH_OTEL_EXPORTER_ENDPOINT` 导出)。

## 许可证

Apache-2.0

> 注:`assets/win-apply/` 内含取自 Alpine Linux 软件源的 GPL-2.0+ 二进制
> (wimlib / mkntfs 及配套库),来源与许可证清单见
> [assets/win-apply/PROVENANCE.md](assets/win-apply/PROVENANCE.md)。

Apache-2.0

### Logo

mammoth gopher 是 **Renée French** 原作 Go gopher(CC BY 3.0)的衍生作品,
以相同许可证改编。见 `assets/brand/`。
