# 已交付台账(M0~M7 与 v1.x)

> 已交付能力的记录面:版本历史 + v1.x 交付明细(含定案注记)。里程碑
> M0~M7 的表在 [09-roadmap.md](09-roadmap.md) §2;路线图只留索引,明细
> 在此。
>
> 来源:2026-12-07 自 09-roadmap.md 迁入(原文为「v1.x 已交付台账
> 2026-09 ~ 2026-11」)。新交付项追加在对应小节,一行一项,带文档指针。

## 1. 版本历史

完整发布说明见 [Releases](https://github.com/3th1nk/mammoth/releases);
日期为 tag 日期。

| 版本 | 日期 | 主题 |
|---|---|---|
| v1.0.0 | 2026-09-18 | M6 运营完备:备份恢复、安全基线、契约冻结 |
| v1.1.0 | 2026-09-19 | agent initramfs + BMC 能力三部曲 + PXE 逃生门 + arm64 引导链 + uniontechos;UOS / agent 真机闭环与弱 BMC 适配 |
| v1.2.0 | 2026-09-22 | Windows Server 装机通路真机闭环(agent apply-image、access.capabilities、boot.installer=auto) |
| v1.3.0 | 2026-11-05 | 装机内核参数逃生口;Windows wimboot-over-PXE 闭环;跨网段 edge 形态;镜像工件库;`targets[].vars` 逐台绑定;BMC 能力面(擦盘 / BIOS 写 / 固件清单 / FRU / SEL 健康);ubuntu24/26、debian12 PXE、arm64 Secure Boot 引导链;沙箱与 MCP server;零注册入门 |
| v1.4.0 | 2026-11-08 | rescue / 装后验收 / BIOS 基线 / decommission 四条生命周期线 + 装机网段地址服务可观测(2288H 真机验证) |
| v1.4.1 | 2026-11-10 | 真机热修:netboot 归因链 nil 崩溃 |
| v1.4.2 | 2026-11-10 | 镜像默认 CMD 对齐能力边界;启动工具预检;builder/prober 占位模式移除;bootc 提交拒绝落地;pending 台账治理 |
| v1.5.0 | 2026-11-16 | 无 BMC 机器全链路(办公 PC 真机实录);浏览器 KVM 搬进引擎(Dell / H3C);dd 压缩镜像识别 |
| v1.6.0 | 2026-11-18 | 控制台粘贴注入;events / logs 双向分页;安装器与引导修复;镜像与部署修复 |

## 2. v1.x 已交付台账(2026-09 ~ 2026-11)

### 安装通路与发行版

- **agent initramfs 安装路径**(v1.1;
  [12-agent-initramfs.md](12-agent-initramfs.md);qemu 双固件 + 真机闭环)——
  后续 dd/rescue/验收/老化 payload 的共同底座
- **镜像直写通路 dd**(2026-11-06 真机全链;2026-11-16 压缩镜像库识别)——
  `image.distro=dd` + format 三档(raw/raw.gz/raw.xz)+ 写入流哈希与读回
  逐字节验证 + CIDATA 槽 firstboot;封装规范见
  [04-install-spec.md](04-install-spec.md) §5.45.1
- **windows 通路**(2026-09-19~24):unattend + SetupComplete 通路(qemu
  受理层验证)、agent apply-image 真机闭环 ×5 轮、用户脚本前后置接入
  (代码落地,验证随窗口)、渲染即拒边界(SupportNone 范式)+ spec 通用
  硬化(checksum 强制 / min_size_gb floor / 静默语义全改渲染即拒)
- **库引用装机源闭环**(2026-11-03,9eded37)——image.id + vMedia 组合
  (库 FilePath / http-ISO URL 对 anaconda 是死源;2288H dracut emergency
  定位):vMedia×kickstart 的 prepare 暂存池树 + PoolTreeURL,渲染三分支
  互斥(nfs 特判 / 池树 / http 真树直通),PXE 侧池树全覆盖;构建期门禁
  兜底(inst.repo=cdrom 即拒)。真树 URL 直通曾被 prepare 暂存误伤
  (目录索引当 ISO 必败),HTTPTreeSource 共享判定补齐。定案:池树暂存
  成本为定案(nfs-ISO loop-mount 流真机不稳定,7c0e751);库行不承载
  nfs:// 源(注册门禁 + fetcher 状态机,绕行 spec 内联 nfs:// 成本低)
- **headless 无带外形态**(2026-11-04 代码:protocol=none + enroll→claim +
  WoL;[13-headless-design.md](13-headless-design.md);2026-11-16 办公 PC
  真机全链收口——enroll→claim→install 全通,
  [operations.md](operations.md) §4.8.1)
- **装后软件源渲染 package_source**(2026-09-24,四方言;
  [04-install-spec.md](04-install-spec.md) §5.5)
- **发行版/复验矩阵**:rocky9 / ubuntu22/24/26 / debian13(双载体真机)、
  uniontechos(双通路真机复核,复验口径已改最新 ISO)、windows2019/2022/
  2025、kylin V11 / rocky10(vMedia UEFI)、22.04-crypt 复验(2026-10-28);
  现行矩阵见 [compat/distros.md](compat/distros.md)

### BMC 能力面

- **四能力接口**:FirmwareInventory / BiosSetter(@Redfish.Settings PATCH,
  ETag If-Match)/ DriveEraser(NIST 800-88,#Drive.SecureErase)/
  Health+SELReader(电源态+传感器表 / SEL 只读 500 条)——两段式确认契约
  (confirm:true + runner 活表二次校验)沿 BIOS→擦盘→decommission 沿用;
  [07-bmc.md](07-bmc.md) §6.1~6.4
- **BIOS 基线模板 + 漂移巡检 + 批量扇出**(2026-11-07;
  [07-bmc.md](07-bmc.md) §6.2)
- **双厂商 KVM 控制台**(2026-11-18):引擎自研 `bmcweb/{id}/kvm`——
  Dell iDRAC6/7/8 走 avct/APCP 自研桥(DVC/ASpeed/文本模式解码 + USB HID
  注入),H3C HDM 走 RFB 直通桥(VNC 认证代填 + 消息过滤),**粘贴注入**
  (ClientCutText → US 键盘逐键,⌘V/Ctrl+V 直贴;真机 E2E 双代固件 +
  浏览器实测);华为仍走 OEM SSO 深链。定案与实录
  [compat/dell.md](compat/dell.md)、[compat/h3c.md](compat/h3c.md);
  部署见 [operations.md](operations.md) §4.9

### 生命周期与运维

- **rescue mode**(2026-11-07,vMedia+PXE 双载体,agent 内存系统 + sshd;
  真机两轮已修复报告预算与 PXE 载体 plan 404,遗留全链闭环实录;
  [07-bmc.md](07-bmc.md) §6.5)
- **装后验收探针**(2026-11-07,acceptance_reports 判定 pass/degraded/fail,
  永不门禁;[06-install-pipeline.md](06-install-pipeline.md) §5)
- **decommission 生命周期动作**(2026-11-07,擦盘→证据采集→retired;
  复投 = 重新盘查;[07-bmc.md](07-bmc.md) §6.6)
- **镜像工件库**(2026-09-24;2026-11-16 压缩件解压算 raw 摘要/跨度落库;
  [04-install-spec.md](04-install-spec.md) §4.1)
- **装前硬件健康门禁**(2026-09-24,探针 smartctl/nvme 采集 +
  `policy.health_gate` off|report|block;
  [04-install-spec.md](04-install-spec.md) §5.6)
- **观测面**:安装器 syslog 通道(vMedia/PXE 双路,2026-09-24)、装机网段
  地址服务可观测 + edge 饥饿上报 + 提交预检(2026-11-07)、启动 DHCP
  探测自检(2026-11-20:plain DISCOVER 无 opt60——引擎应答门与
  OnObserve 天然静默,防自答与 pending 污染;POOL/PROXY/external 三形态
  分类矩阵,log + events 双通道,serve/edge 双挂点;
  [operations.md](operations.md) §4.5.0)
- **PXE 工程**:外部 DHCP+TFTP 逃生门(`MAMMOTH_PXE_MODE=external`)、
  arm64 引导链(qemu SB 验证,投递层待 ARM 真机)、proxy 模式 UEFI NBP
  链选择(`shim|ipxe`)、agent PXE 载体 modloop 修复(4b75b7b;miniproot
  载体换代真机收口)、**配置面收敛**(2026-11-20:`MAMMOTH_PXE_ENABLED`
  并入 `MAMMOTH_PXE_MODE` 三值 builtin|external|off——4 态含死态收敛为
  3 态全有效;kit 导出解耦出 external,builtin+edge 混合拓扑解锁;池预留
  段守卫——静态 `ip=` 只写本段机器,跨段机器回落段内站点 DHCP)、
  **edge-pool**(2026-11-20,当日立项当日落地)——远段无站点 DHCP 的
  地址服务:引擎导出 armed/enroll MAC 清单端点
  (`/netboot/pool-manifest.json`,ETag = body hash),edge `--dhcp-pool`
  按清单门控发一体 OFFER(租约+引导)——决策留在引擎、执行搬到 edge,
  与 proxyDHCP per-MAC script 同构;新分配存活探测(ProbeAlive 提取共享,
  phantom 租约避让段内静态设备;顺带堵上引擎 enroll 路径的探测缺口);
  edge compose 补 NET_BIND_SERVICE(nonroot 绑 67 必 EPERM 的既有缺口);
  [operations.md](operations.md) §4.5、[11-pxe-walkthrough.md](11-pxe-walkthrough.md)

### 台账未及录入的交付(按 git 历史补录)

路线图台账最后一次更新在 2026-11-21,以下条目按提交记录补录。

- **声明式 storage.lvm 卷组**(2026-11-05,440d2fc)——新建卷组 +
  keep:vg 重装保留,四方言落地;[04-install-spec.md](04-install-spec.md) §5.1.1
- **机器面 RAID 卷生命周期管理**(2026-11-21,c6abc38)——建/删卷动作 +
  raid 拓扑端点;[07-bmc.md](07-bmc.md) §6.7
- **TFTP 协商分型 + edge raw 接收通道**(2026-11-21)——按固件家族分型
  (OACK 协商 / classic 512 回退),raw 通道救回坏 checksum 的 DISCOVER;
  .74 PXE 装机六阶段全绿,实录见
  [runbooks/verification-backlog.md](runbooks/verification-backlog.md) §2
- **kylin V10 netRepair v2**(2026-11-22,f98b287)——`%pre` 修 ifcfg 后
  重枚举网卡驱动,真机回归完全无人值守;
  [compat/distros.md](compat/distros.md) kylin 节
- **centos8 驱动**(2026-11-23,080cbd7;2288H vMedia 真机闭环 1f681c4)——
  RHEL8 代 anaconda 方言;[compat/distros.md](compat/distros.md)
- **RHEL8 代驱动 PXE 支持诚实标注**(2026-11-24,c0fdf92)——
  `pxe_support=partial`,门禁放行并告警
- **configure_raid no-op 标记**(2026-11-24,cf4b546)——直通打 noop 标记,
  控制台渲染跳过而非显示毫秒时长
- **iPXE 租约静态兜底**(2026-11-26,097d66a)——`ip=dhcp` 段展开为运行时
  自适应分支;[operations.md](operations.md) §4.5.0、
  [related-work.md](related-work.md) §9.4
