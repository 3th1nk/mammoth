# ADR-0001:发行版接入不做声明化 distros.json,保持类型化 Go 注册表

- **状态**:已定案
- **日期**:2026-09-18
- **出处**:09-roadmap.md 决策记录(roadmap 旧编号「下一阶段」第 3 项),
  2026-12-07 迁入

## 背景

竞品对照(Cobbler 的 `distro_signatures.json`:每发行版一条声明,社区
维护,加新发行版不改代码)提出把发行版接入声明化——用数据文件替代 Go
代码。曾为此全量落地:12 个发行版声明化为 distros.json。

## 决定

评估后同日 revert,收敛为类型化 Go 注册表。声明文件是假性降本:接入成本
在模板 Go + 真机验证,而非注册面(三方言连环修为证)。

## 保留收益

`distros[].family` 契约导出;ubuntu 架构修正(amd64-only)。

## 关联

完整决策记录见 [06-install-pipeline.md](../06-install-pipeline.md) §6;
池能力建模(boot_pool vs system_pool)结论留在
[12-agent-initramfs.md](../12-agent-initramfs.md) §6 备用。后来对
netboot.xyz 声明式注册表的对照得出同一判断,见
[related-work.md](../related-work.md) §9.2。
