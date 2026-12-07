# 验证挂账清单(已交付项的遗留验证)

> 目的:跟踪**代码已交付、但验证等级尚未到真机**的条目,是
> [09-roadmap.md](../09-roadmap.md)「Now · 验证挂账清账」的跟踪面。
> 收口一条勾一条,并把结论回写 compat 矩阵与对应设计文档;「等硬件 /
> 等窗口」的阻塞原因写在条目里,排真机窗口时一眼挑出可做项。
>
> 状态核对:2026-12-07(自 09-roadmap.md 迁入,按既有实录逐条核对;
> 迁入时仅「kylin V10 NM 卡死」一项已收口,其余保持原状)。

## 0. 挂账条目

### 网络与引导

- [ ] **relay 跨网段真机回归**——等网络设备 ip helper 协调窗口;giaddr
  应答已有单测([11-pxe-walkthrough.md](../11-pxe-walkthrough.md) §4);
  edge 跨网段形态已真机全链,仅 relay/giaddr 形态待。
- [ ] **arm64 投递层真机**——等 ARM 机器;SB 签名链 qemu 已验,投递层与
  x64 共享代码 + opt 93=11 单测覆盖。

### 发行版与通路

- [ ] **Windows 用户脚本前后置 qemu/真机验证**。
- [ ] **package_source 四方言真机回归**。
- [ ] **rocky10 PXE 复核**。
- [ ] **22.04-crypt 的 bond 声明**——等 eno2 接线。
- [ ] **2288H 单机轮装顺序覆盖**——22/24/rocky9 已证明可行;kylinv10
  vMedia 已加入(2026-11-21)。
- [x] **kylin V10 NM 卡死**——真因 2026-11-21 定案(dracut 静态网 → NM
  运行态 strict-unmanaged);修复 = netRepair v2(`%pre` 修 ifcfg 后重
  枚举网卡驱动,`f98b287`,替代「去 dracut 静态网」初案);2026-11-22
  真机回归**完全无人值守、六阶段绿**。根因与现场实证见
  [compat/distros.md](../compat/distros.md) kylin 节。

### BMC 与生命周期

- [ ] **健康门禁探针 smartctl/nvme 采集核验**。
- [ ] **BIOS 漂移巡检真机扇出**——BiosSetter 活读/写形态 2288H 已实录。
- [ ] **decommission 真机轮**——擦盘→证据采集→retired;DriveEraser 对
  LSI 卷支持度已有真机结论。已知约束:2288H 的 iBMC 6.41 无 SecureErase
  动作([compat/README.md](../compat/README.md) 适配面表),全链绿要在
  具备擦除能力的机型上补。
- [ ] **rescue 全链闭环实录**——真引导已真机实证;两轮真机修复(报告
  预算、PXE 载体 plan 404)后,报告→释放未实录。
- [ ] **验收探针 qemu + 真机轮**。

### 硬件边际

- [ ] **LITEON 目标盘换线后复测窗口保留**——dd 直写硬件边际,
  [operations.md](../operations.md) §4.8.1。

## 1. 已移出本清单(2026-11-20 核实收敛)

headless 真机全链(enroll→claim→install→WoL,operations §4.8.1)、dd 真机
端到端(2288H 六轮 + 办公 PC 直写)、ubuntu26 确认门、UOS 双通路复核、
kylin V11 / rocky10(vMedia)、agent PXE 载体(miniproot 换代)——均已
真机收口。

## 2. 背景实录:.74 跨网段与 PXE 直测(2026-11-21)

按时间顺序的现场记录,保留原始判断(含后被推翻的),防止重查。

**2026-11-21 增补实测**:**.74 跨网段 vMedia 装机六阶段绿**(ubuntu24 库
引用,BMC 挂 .250 NFS ISO,`.221` 在线;HANDOFF §装机实测会话)——
顺带实证三条:iBMC PXE 固件发包缺陷(LOM1 DISCOVER UDP checksum 错,
内核丢包 → Linux DHCP 服务全收不到 → PXE-E18;**待 tcpdump -v 独立
复核**,修复方向 = edge raw 接收通道,候选)、console/KVM 与 boot
并发的 set_boot_device 412(修复 58d3831 待部署)、spec.network
match.mac 必须跟实际接线口(LOM1=97,旧记 94 渲染 = 装后地址死)。

**11-21 续**:**edge raw 接收通道落地**(AF_PACKET 67/4011 + TFTP 69
会话端口注册表重注入),PXE 直测推进到 TFTP 卡 block 1-4 间歇
(raw 收 DISCOVER/OFFER/租约全通——客户端 ACK 间歇丢,**SO_RCVBUF
未解**,调试入口见 HANDOFF §PXE 直测会话;另证:.107 dnsmasq 与
edge-pool 并存的双 DHCP 混战、KVM 未开时 412 不触发)。

**11-21 终**:**TFTP 协商分型落地**(OACK 的 block-0 ACK 分型:ACK 的
固件走协商 blksize(RFC 2348),静默的回退 classic 512——Insyde 与
iBMC 两类固件的兼容层)+ **PXE 直测终局:端到端根因修复,通道复活**。
双模式卡客户端第 5 包的谜底 = **edge 自身两个缺陷,固件无恙**:
①raw 通道消费端判定反转——ParseFrame 的 checksumOK 被按反义消费,
好包重注入(每个 ACK 到会话 socket 两份,lockstep 错乱互等)、坏
DISCOVER 反被跳过(raw 通道立项要救的包从未被救过);"固件 TFTP 栈
缺陷、交互随机卡死"的此轮指控全部推翻;②池 router 硬绑 NextServer
——DHCP 服务者与网关被武断绑死,iPXE 拿 gw=<edge> 而宿主 FORWARD
policy DROP,跨段 HTTP 拉脚本死;修复 = 按主机路由表推导段网关为
默认(不赌 .1 惯例、不假定自网关)+ --dhcp-gateway 显式覆盖。
**端到端实证:.74 PXE 装机六阶段全绿**(boot/TFTP/iPXE HTTP/NFS
root/autoinstall/verify_ready 带内探,.221 在线)——固件在 classic
512 + 单投递下与 iPXE 链完全兼容;附带包级实录:固件拒 OACK(tsize)
回 ERROR(8) "User aborted the transfer",blksize-only RRQ 走纯
classic = 可用形态(分型已覆盖)。教训沉淀:ParseFrame 有矩阵测试
而消费端无测试,判定反转带绿上线——**契约必须钉在消费侧**。
