# 架构决策记录(ADR)

> 记录**已评估并定案**的方向性选择,避免重新论证。仍在排期中的候选不写
> ADR(见 [09-roadmap.md](../09-roadmap.md) 的 Later);带触发条件的搁置项
> 可以写,状态标「搁置」并写明重开条件。
>
> 2026-12-07 起设:首批五条自 09-roadmap.md 的决策记录迁入,按决定日期
> 编号。

## 格式

一条决策一个文件:`NNNN-<英文短名>.md`,内容为标题、状态、日期、背景、
决定、依据、重开条件(如有)。编号只增不减;决定被推翻时不改原文,追加
新 ADR 并把旧条状态改为「已被 NNNN 取代」。

## 索引

| 编号 | 决策 | 状态 | 决定日期 |
|---|---|---|---|
| [0001](0001-typed-distro-registry-over-declarative-signatures.md) | 发行版接入不做声明化 distros.json,保持类型化 Go 注册表 | 已定案 | 2026-09-18 |
| [0002](0002-office-pc-batch-install-split-scope.md) | 办公电脑批量安装:分场景重审 | 已定案 | 2026-09-19 评估 / 2026-11-04 重审 |
| [0003](0003-no-cli-or-terraform-provider.md) | 不做官方 CLI / Terraform Provider | 已定案 | 2026-11-07 |
| [0004](0004-bootc-oci-install-entry-closed.md) | bootc/OCI 直装:提交入口关闭 | 搁置(带重开条件) | 2026-11-07 |
| [0005](0005-single-media-base-uri.md) | MediaBaseURI 不拆旋钮、vMedia 不换协议 | 已定案 | 2026-11-20 |

## 留在设计文档内的决策(未迁入,按主题索引)

- 契约「仅新增演进」与发布流程 → [09-roadmap.md](../09-roadmap.md) 版本策略
- 应答文件不开放调用方自定义(2026-09-19)→
  [06-install-pipeline.md](../06-install-pipeline.md) §8
- 技术栈选型(Go、PostgreSQL、表队列、IPMI 纯 Go、埋点先行、iPXE 随仓库
  分发)→ [10-tech-stack.md](../10-tech-stack.md) §2 D1~D7
- 发行版接入方式的完整论证、池能力建模(boot_pool vs system_pool)→
  [06-install-pipeline.md](../06-install-pipeline.md) §6、
  [12-agent-initramfs.md](../12-agent-initramfs.md) §6
- 竞品做法的取舍(金镜像工厂不跟、cloudbase-init 不用、引导器自升级不
  借鉴等)→ [related-work.md](../related-work.md)
- dd 通路的交付记录与定案注记、镜像封装规范 →
  [delivered-ledger.md](../delivered-ledger.md)、
  [04-install-spec.md](../04-install-spec.md) §5.45
