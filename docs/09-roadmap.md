# 09 · 演进路线

> **当前状态(2026-12-07)**:v1.6.0 已发布。M0~M7 全部交付;v1.x 的能力面
> 见 §2,交付明细与版本历史见[交付台账](delivered-ledger.md)。
>
> 2026-12-07 整理:改为 Now / Next / Later 三栏,条目一行一项(目标 ·
> 验收信号 · 触发条件)。已交付明细、决策记录、已交付项的遗留验证、dd
> 镜像封装规范各自迁出(去向见 §1);此前版本见 git 历史。

## 1. 组织方式

路线图回答的是「什么在挡真实部署」,不是「竞品还有什么」。

- **立项依据只有四类**:真实用户需求 / 故障复盘 / 标准·合规要求 / 挡路
  的架构债。竞品调研只作实现参照,不作优先级依据。先例:竞品扫描立项的
  三项(声明化接入、Terraform provider、bootc 直装)均已收回
  ([ADR-0001](adr/0001-typed-distro-registry-over-declarative-signatures.md)、
  [ADR-0003](adr/0003-no-cli-or-terraform-provider.md)、
  [ADR-0004](adr/0004-bootc-oci-install-entry-closed.md));真实需求带出的
  headless 已交付([ADR-0002](adr/0002-office-pc-batch-install-split-scope.md))。
  竞品调研里值得吸收的是工程细节——syslog sink、apt signed-by、租约静态
  兜底,均已落地(见 [related-work.md](related-work.md))。
- **三栏**:Now = 正在做或接下来就做;Next = 依据充分、尚未开工;
  Later = 带触发条件的候选,触发才立项,不排期。
- **每项一行**:目标 / 验收信号(怎么算做完)/ 触发条件(Later 必填)/
  关联文档。条目尚未逐项建 issue,建后在行内补链接。
- **完成的标准含验证等级**:单测 → qemu → fake BMC 验收 → 真机
  (厂商 × 固件 × 载体)。只到「代码落地」的项不算交付,挂入
  [验证挂账清单](runbooks/verification-backlog.md)。

迁出去向:

| 内容 | 去向 |
|---|---|
| 已交付明细、版本历史 | [delivered-ledger.md](delivered-ledger.md) |
| 决策记录(已评估并排除 / 搁置) | [adr/](adr/README.md) |
| 已交付项的遗留验证(原「真机窗口回归清单」) | [runbooks/verification-backlog.md](runbooks/verification-backlog.md) |
| dd 镜像封装规范 | [04-install-spec.md](04-install-spec.md) §5.45.1 |

## 2. 已交付(索引)

### 里程碑

| 里程碑 | 交付 | 版本 |
|---|---|---|
| M0 骨架与通用带外 | OpenAPI 3.1 契约(oapi-codegen+gin)单二进制多模式入口;BMC 驱动接口 + Redfish/IPMI(电源/引导/虚拟介质);job/task 状态机;credential/machine 注册 | — |
| M1 盘查:规格级 | Redfish 盘查 → `machine.hardware`;厂商兼容矩阵框架(docs/compat/) | — |
| M2 盘查:分区级 | inband_ssh 探针 → layout 快照、版本化保留策略 | — |
| M3 首个发行版端到端 | Rocky 系 kickstart 驱动 + 介质重打包 + 五阶段流水线 + 批量 job | v0.1 |
| M4 保留分区 | 分区块级复用(keep 档) | v0.2 |
| M5 第二发行版与矩阵化 | ubuntu(autoinstall)/debian(d-i)驱动 | v0.3 |
| M6 运营完备 | 备份恢复、安全基线、契约冻结(边界定案 2026-09-18:就地落地) | v1.0 |
| M7 PXE/iPXE 网络引导 | 三方言四镜像真机全链(虚拟介质+PXE 双载体)、shim+grubnet Secure Boot、零注册入门(enroll/claim/固件门禁) | 2026-09 |

### v1.x 能力面

**安装通路与发行版**

| 能力 | 时间 / 版本 | 权威文档 |
|---|---|---|
| agent initramfs 安装路径 | v1.1 | [12-agent-initramfs.md](12-agent-initramfs.md) |
| 镜像直写通路(dd 整盘镜像直写) | 2026-11-06 真机全链 | [04-install-spec.md](04-install-spec.md) §5.45(封装规范 §5.45.1) |
| windows 通路(unattend / agent apply-image) | 2026-09 | [compat/distros.md](compat/distros.md)、[runbooks/windows-agent-apply.md](runbooks/windows-agent-apply.md) |
| 库引用装机源闭环 | 2026-11-03 | [operations.md](operations.md) §4.5.0 |
| headless 无带外形态 | 2026-11-16 真机收口 | [13-headless-design.md](13-headless-design.md);[operations.md](operations.md) §4.8 |
| package_source / 健康门禁 / storage.lvm | 2026-09-24 / 2026-09-24 / 2026-11-05 | [04-install-spec.md](04-install-spec.md) §5.5 / §5.6 / §5.1.1 |
| 发行版矩阵 | 持续 | [compat/distros.md](compat/distros.md) |

**BMC 能力面**

| 能力 | 时间 / 版本 | 权威文档 |
|---|---|---|
| BMC 四能力接口(固件清单 / BIOS 写 / 擦盘 / 健康 + SEL) | v1.1 | [07-bmc.md](07-bmc.md) §6.1~6.4 |
| BIOS 基线模板 + 漂移巡检 + 批量扇出 | 2026-11-07 | [07-bmc.md](07-bmc.md) §6.2 |
| KVM 控制台(Dell / H3C,粘贴注入) | 2026-11-18 | [compat/dell.md](compat/dell.md)、[compat/h3c.md](compat/h3c.md);[operations.md](operations.md) §4.9 |
| 机器面 RAID 卷生命周期管理 | 2026-11-21 | [07-bmc.md](07-bmc.md) §6.7 |

**生命周期与运维**

| 能力 | 时间 / 版本 | 权威文档 |
|---|---|---|
| rescue mode | 2026-11-07 | [07-bmc.md](07-bmc.md) §6.5 |
| 装后验收探针 | 2026-11-07 | [06-install-pipeline.md](06-install-pipeline.md) §5 |
| decommission 生命周期动作 | 2026-11-07 | [07-bmc.md](07-bmc.md) §6.6 |
| 镜像工件库 | 2026-09-24 | [04-install-spec.md](04-install-spec.md) §4.1 |
| 观测面(安装器 syslog 通道 / 装机网段地址服务可观测 / 启动 DHCP 探测自检) | 2026-09-24 ~ 11-20 | [operations.md](operations.md) §4.5.0;[02-architecture.md](02-architecture.md) §5.2 |
| PXE 工程(external 逃生门 / arm64 链 / NBP 链选择 / 配置面收敛 / edge-pool / 租约静态兜底) | 2026-09 ~ 11 | [operations.md](operations.md) §4.5;[11-pxe-walkthrough.md](11-pxe-walkthrough.md) |

交付明细、定案注记与版本历史见[交付台账](delivered-ledger.md)。

## 3. Now

验证闭环与可信交付链排在所有新功能之前:产品的卖点是「证据化流水线」,
而装机链路自身还缺持续回归与防篡改。

| # | 主题 | 条目 | 目标 | 验收信号 | 关联 |
|---|---|---|---|---|---|
| N1 | 验证闭环 | 验证挂账清账 | 已交付项的遗留验证逐条收口 | 挂账清单清零,或只剩标注了阻塞原因(等硬件 / 等固件)的条目 | [验证挂账清单](runbooks/verification-backlog.md) |
| N2 | 验证闭环 | QEMU 引导回归进 CI | `scripts/*-dev` 的 qemu 引导验证进 nightly,不占真机窗口 | agent / PXE / 探针三条 qemu 链在 nightly 跑绿,失败能定位到阶段(需要发行版 ISO 的 uos / windows 链留在本地) | `scripts/agent-dev`、`scripts/pxe-dev`、`scripts/probe-dev`;`internal/sandbox`;[test-baselines.md](runbooks/test-baselines.md) |
| N3 | 验证闭环 | 真机事实落进内嵌兼容矩阵 | `docs/compat/*.md` 的厂商实录转成运行时条目 | `internal/bmc/compat/matrix/` 不再为空,有加载与匹配测试 | [compat/README.md](compat/README.md);[07-bmc.md](07-bmc.md) §4 |
| N4 | 验证闭环 | 首装成功率与阶段耗时指标 | 流水线质量可度量,回归有基线 | Prometheus 暴露首装成功率与阶段耗时,运维手册给出查询 | [02-architecture.md](02-architecture.md) §5.2;`internal/obs/metrics.go` |
| N5 | 可信交付链 | 发行物签名与 SBOM | release 产物可验证来源与成分 | 二进制 / 归档带签名与 SBOM;校验步骤写进升级手册 | `.goreleaser.yaml`;`.github/workflows/release.yml`;[operations.md](operations.md) §5 |
| N6 | 可信交付链 | 容器镜像发布并签名 | 镜像推 registry 并签名,compose 引用已发布镜像 | `docker pull` 即得,部署不再要求本地构建 | `deploy/compose.*.yml`;`docker-bake.hcl` |
| N7 | 契约治理 | 契约破坏性变更门禁 | 「契约仅新增演进」由工具守护 | CI 对 `api/openapi.yaml` 做破坏性变更检查;`info.version` 与契约版本对齐 | `api/openapi.yaml`;`Makefile` |

## 4. Next

依据充分、尚未开工。

| 主题 | 条目 | 目标 | 验收信号 | 依据 |
|---|---|---|---|---|
| 可信交付链 | netboot 内容验签 | NBP 之后的引导脚本与 kernel/initrd 可验证,不再明文裸奔 | 同网段篡改脚本或内核时引导拒绝;Secure Boot 降级形态有既定行为 | [related-work.md](related-work.md) §9.4;[security-baseline.md](security-baseline.md) §3 |
| 可信交付链 | shim/grub 吊销跟踪 | 固件 dbx / SBAT 更新使旧 shim 失效时可发现 | 钉版有上游版本对照检查;失效先例进 compat | `assets/pxe/PROVENANCE.md`;2288H shim 链降级先例 |
| 可信交付链 | 镜像发布者验证 | 镜像库注册期验证发布者签名 | 未签名或签名不匹配的镜像被拒或显式告警 | dd 写盘流校验已覆盖完整性,发布者真实性属注册期;与 N5 共用密钥体系(OCI 签名) |
| 可信交付链 | TPM 度量证据 | 装后 TPM 度量启动证据进验收报告 | 有 TPM 的机型上,验收报告含度量摘要 | 标准·合规;是 Later「TPM2 + LUKS」的前置 |
| 生命周期 | 硬件老化 / 验收测试包(burn-in) | `run_diagnostics` 动作:agent 内存态跑 stress-ng / memtest / fio,GPU 机型用 DCGM(`dcgmi diag`);结果入 `acceptance_reports` 同表,4~24h 分档;载体 / 互斥门复用 rescue | fake + qemu 验收通过,报告可读 | 真实需求(数据中心上架必做老化);验收探针只做了采集半边。[related-work.md](related-work.md) §8.1 |
| 身份与密钥 | 主密钥轮换 | 密钥版本化或接 KMS,轮换不重建凭证 | 换密钥后存量凭证可解 | 标准·合规;现状是轮换 = 重建全部凭证([security-baseline.md](security-baseline.md) §2) |
| 身份与密钥 | API 鉴权接 OIDC + RBAC | 外部 IdP 适配点落地,高危动作与装机权限可分离 | 静态 token 仍可用;OIDC 下按角色授权,审计事件带身份 | 标准·合规;适配点已预留([security-baseline.md](security-baseline.md) §1) |
| 身份与密钥 | token 在线轮换与吊销 | 不重启即可吊销 | 已吊销 token 立即失效 | [security-baseline.md](security-baseline.md) §1 余项 |
| 身份与密钥 | BMC 凭证轮换 | `rotate_credential` 动作:Redfish ManagerAccount Password PATCH,两段式确认,新密码只写 | 改密后旧会话失效——先验新凭证可登录再落终态;批量走既有 job | 标准·合规;[related-work.md](related-work.md) §8.1 |
| 分发与反馈回路 | 零构建评估路径 | 用已发布的二进制 / 镜像完成沙箱评估 | 不装 Go、不编译即可跑通 `sandbox up` 或 compose 环境 | README 快速开始目前要求源码构建 |
| 分发与反馈回路 | 反馈入口 | 开 Discussions,加 issue 模板(机型报告 / 厂商样本),设 adopters | 兼容矩阵「随社区报告增长」有提报入口 | [compat/README.md](compat/README.md) |
| 契约治理 | 弃用策略 | 契约字段弃用带公告期 | 弃用字段在契约中有标注,有公告期与移除规则 | [03-api.md](03-api.md) |
| 验证闭环 | IPv6 双栈兼容审计 | 摸清 BMC 地址、spec.network、PXE / DHCP 对 IPv6 的覆盖面 | 审计结论列出缺口与是否立项 | 代码里 IPv6 仅零星出现(含 `ipv6.disable=1`),未逐层验证 |

## 5. Later(候选,触发才立项)

不排期。每条写明触发条件;§5.5 只记录,连触发条件都不设。各条的竞品
原型与证据见 [related-work.md](related-work.md) §7~§9。

### 5.1 生命周期动作

- **固件升级**(Redfish UpdateService 写路径)——任务化固件下发:两段式
  确认 + 202 任务轮询 + 版本回读校验;缺能力 422 沿契约先例。前置:iBMC
  对 UpdateService 的支持度与固件包形态真机核验(华为 / 浪潮各一轮)。
  触发:真实机型需求且具备回滚方案(变砖风险高)。
- **TPM2 + LUKS sealed key**——spec.storage 增密档意图(LUKS)+ TPM2
  sealing(Clevis 渲染);发行版通路按方言分型(anaconda 原生声明 /
  autoinstall+preseek 走 late-commands),agent 通路全自持。触发:客户
  合规要求(等保 / 信创)。前置:2288H TPM 真机摸底。
- **自定义 iPXE 引导脚本逃生门**——暴露「引导项覆盖」端点,token 生命
  周期沿任务先例。触发:真实诉求。
- **重置密码动作**——rescue 同型 one-shot agent payload(内存态 chroot
  改密),复用载体 / 互斥门,不进安装流水线。触发:真实诉求。
- **带内硬 RAID(agent storcli payload)**——不依赖 BMC OEM 的
  VolumeCreator,headless 机器也能配 RAID,渲染即拒面可收窄。触发:
  BMC 不支持 VolumeCreator 的真实机型,或 headless 机型需要 RAID。

### 5.2 规模化与 GPU / AI 机群

- **批量扇出编排**——标签 / 分组 + 限速 + 失败熔断;前置 = 机器标签面。
  触发:单批次规模超出人工编排的舒适区(约百台起)。
- **硬件画像自动标签**——batch-labels 之上的规则化:盘查 schema 简单
  谓词自动打标(gpu / nvme-raid / 10gbe 等),是批量扇出与 GPU 机群分组的
  前置。触发:同上。
- **发现规则 / 自动 claim**——在 pending_machines→claim 的人工升格之上
  加 claim 规则(按 MAC 前缀 / 机型 / 固件底座匹配 → 自动升格 + 赋标签 /
  BIOS profile),纯策略层不动契约;与 BIOS 基线、批量扇出联动。触发:同上。
- **装机容量轮**——并发 vMedia 会话上限、数百台级压测;大规模 dd 的
  带宽优化(如 BitTorrent 分发)可一并评估。触发:首个百台级部署。
- **GPU / DPU 机型探针**——lspci class / NUMA 入档案。触发:GPU 机群接入。
- **AI / GPU 机群 bring-up 模板**——GPU 健康面(ECC / 温度)入盘查 →
  burn-in 的 GPU 压测 → 驱动 / CUDA 经 package_source + scripts 模板化,
  打包为可复用模板。触发:真实 GPU 机群需求。
- **DPU 装机**——等硬件。

### 5.3 引导、网络与发行版

- **UefiHttp**(Redfish HTTP Boot)——等多厂商真机(OEM URI 各异,单台
  华为验不出跨厂商)。
- **驱动注入机制**——现状无 dracut --add-drivers / 驱动盘(DD)机制,
  发行版通路依赖介质 inbox 驱动。候选形态按成本递增:①compat 矩阵记
  known_defects(零代码)→ ②PXE 引导树外挂驱动目录 + %post dracut 重建
  → ③安装器驱动盘注入(inst.dd,装前生效)。触发:真实机型因驱动缺失
  装机失败且载体切换不可行。
- **openEuler 驱动接入**——24.03 是 anaconda RHEL9 代际,kickstart 与
  rocky9 同方言,接入成本 = rocky9 家族驱动注册 + 支持矩阵行 + 真机
  验证。触发:随复验窗口顺带,或客户需求。
- **iPXE sanboot HTTP 直挂 ISO**——免任务级重打包,但 sanboot 引导的是
  ISO 自带引导器(内核参数 / 应答无法注入),适用面 = rescue / live
  介质、自带应答机制的原盘、vMedia 死路机型逃生门;UEFI 侧支持度未验证
  且 SB 不可用(裸 iPXE)。触发:真实 rescue 场景。
- **边缘地址服务实时门控**——fail-closed + TTL 负缓存设计已定稿
  (2026-11-18 整理前的 git 版本)。触发:edge 出现「未登记 MAC 白吃
  地址」的真实问题;当前 dnsmasq allowlist 已覆盖第一层。
- **共享二层地址治理**——邻机占址归属 / 装机段划段,线下协调;与 relay
  回归绑 [test-baselines.md](runbooks/test-baselines.md) 基线表滚动执行。
- **bootc / OCI 直装**——提交入口已关闭
  ([ADR-0004](adr/0004-bootc-oci-install-entry-closed.md)),代码与契约
  自持。触发:持有 OCI OS 镜像流水线的真实客户出现。

### 5.4 集成与架构

- **库存导出 NetBox DCIM**——webhook 投递器已有,加 NetBox 适配器
  (机器 / 网卡 / 盘 → device / component);mammoth 仍不做权威资产管理。
  触发:使用 NetBox 的真实部署。
- **跨机器 Raid / LVM 拓扑编排**——单机 storage.lvm 已落地,剩余为跨
  机器拓扑面。触发:多机共享存储拓扑的真实需求。
- **Redfish Host Interface**(host↔BMC 带内通道,DMTF 标准;常见形态为
  169.254 链路本地地址)——服务器 BMC 经 NCSI / 共享网卡与宿主 OS 之间
  存在链路本地直连(如 Dell iDRAC 169.254.0.1、华为 iBMC 169.254.95.118)。
  形态 = 带内探针复用 redfish driver,作 `probe: auto`
  降级链的又一臂:无独立管理网部署(边缘机房 / 单机交付)下经宿主 OS
  直连采集盘查 / 健康 / SEL。前置:各厂商链路本地地址与凭证边界摸底
  (入 compat 矩阵);固件默认开关不一,只作增强通路,永不作注册主路径。
  触发:无管理网场景的真实需求。
- **引擎池树升格一等 apt 源**——带签名元数据(apt-ftparchive + 签名
  密钥管理,设计后议)。现状:建议 `MAMMOTH_UBUNTU_APT_MIRROR` 指向带
  InRelease 的本地镜像(aptly / reprepro)。触发:现状不满足的真实部署。
- **生成式 client 的 pkg/ 化**——输出进 `pkg/api/client` 供外部 import。
  触发:出现第一个仓库外 Go 消费方
  ([03-api.md](03-api.md))。
- **gRPC 内部面间协议**——当前队列 + DB 足够。触发:队列 / DB 成为实测
  瓶颈。
- **英文运维文档**——设计文档与运维手册目前只有中文(贡献指南约定)。
  触发:海外用户出现。

### 5.5 场景观察(不立项)

等真实需求触发;细节见 [related-work.md](related-work.md) §8.3。

- **多站点管理面**——edge 代理只管到网段级;多机房统一面与单二进制
  边界冲突。
- **白盒交换机 ZTP**(ONIE / SONiC)——netboot 基建可复用,但跨域。
- **无盘常驻节点**(Warewulf 谱系)——与「落盘安装」哲学相反。
- **TPM 远程度量认证**(Keylime 式)——TPM2 + LUKS 之上的延伸。
- **SEL 带外健康 watch**(BMC SEL 轮询 → 事件 → webhook)——SEL 读
  已有,成本低,可作健康面小补充。
- **周期带外巡检**(异常 → 事件 → webhook)。
- **不可变 OS 舰队管理**(Elemental / Omni,OS 级 A/B 升级)——mammoth
  装完即交棒,不跟。

## 6. 已排除与搁置

决策记录已迁入 [docs/adr/](adr/README.md),此处只列结论:

| 决策 | 结论 |
|---|---|
| [ADR-0001](adr/0001-typed-distro-registry-over-declarative-signatures.md) 发行版接入声明化 | 不采用,保持类型化 Go 注册表 |
| [ADR-0002](adr/0002-office-pc-batch-install-split-scope.md) 办公电脑批量安装 | 分场景:Linux 全新安装纳入(headless,已交付);Windows / 应用镜像克隆维持排除;Windows 裸装按单评估 |
| [ADR-0003](adr/0003-no-cli-or-terraform-provider.md) 官方 CLI / Terraform Provider | 不做;重开条件 = IaC 化调用方真实出现 |
| [ADR-0004](adr/0004-bootc-oci-install-entry-closed.md) bootc / OCI 直装 | 搁置,提交入口关闭;重开条件 = 持有 OCI OS 镜像流水线的真实客户 |
| [ADR-0005](adr/0005-single-media-base-uri.md) MediaBaseURI 拆旋钮 / vMedia 换协议 | 维持现状 |

产品边界层面的「明确不做什么」见 [01-overview.md](01-overview.md) §5。

## 7. 版本策略

- M3 = v0.1;M4 = v0.2;M5 = v0.3;M6 = v1.0(2026-09-18 就地落地:契约
  仅新增演进,破坏性变更进 v2 讨论)
- v1.x 各版本内容见[交付台账](delivered-ledger.md) §1;v1.x 迭代全程
  未破「仅新增演进」原则
- 发布流程:`git tag vX.Y.Z && goreleaser release --clean`(amd64/arm64,
  版本与 commit 经 ldflags 注入)

## 附:旧指针对照

代码注释与 `api/openapi.yaml` 的描述里仍有按旧编号引用路线图的地方
(「docs/09-roadmap.md 下一阶段 N」),对照如下;注释更新完后可删本表。
编号取自 2026-11-18 整理前的「下一阶段」清单。

| 旧引用 | 现去向 |
|---|---|
| M6 / M7 | §2 里程碑 |
| 下一阶段 1(agent initramfs)、2(BMC 能力接口)、4(PXE 余项)、6(镜像工件库)、7(package_source)、8(健康门禁)、10(镜像直写通路)、11(rescue)、12(验收探针)、13(BIOS 基线)、18(decommission) | 已交付:§2 索引与交付台账;遗留验证见验证挂账清单 |
| 下一阶段 3(声明化接入)、14(CLI / Terraform) | ADR-0001、ADR-0003 |
| 下一阶段 5(Windows 用户脚本) | 已交付(代码),验证挂账 |
| 下一阶段 9(等条件组) | §5 Later |
| 下一阶段 15(固件升级)、17(TPM2 + LUKS) | §5.1 |
| 下一阶段 16(bootc) | ADR-0004;§5.3 |
| 下一阶段 19(P3 候选组)、24(P2 候选组) | §5 |
| 下一阶段 20(burn-in) | §4 Next |
| 下一阶段 21(BMC 凭证轮换) | §4 Next |
| 下一阶段 22(发现规则)、23(硬件画像自动标签) | §5.2 |
| 「镜像直写通路」封装规范 | [04-install-spec.md](04-install-spec.md) §5.45.1 |
| 「等条件组」 | §5 Later |
| 「真机窗口回归清单」 | [runbooks/verification-backlog.md](runbooks/verification-backlog.md) |
| 「已评估并排除的方向」 | [docs/adr/](adr/README.md) |
