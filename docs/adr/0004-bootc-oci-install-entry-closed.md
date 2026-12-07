# ADR-0004:bootc/OCI 直装——提交入口关闭

- **状态**:搁置(带重开条件)
- **日期**:2026-11-07
- **出处**:09-roadmap.md 等条件组,2026-12-07 迁入

## 背景

OS 交付镜像化是行业风向:RHEL 10 Anaconda 新增 `bootc` kickstart 指令,
安装器直接从 OCI registry 拉容器镜像完成安装。本项目的 bootc 通路代码
已落地并自持(render/bootc 驱动 + agent `MAMMOTH_BOOTC` 分支 + 提交门)。

## 决定

**提交入口关闭**(v1.4.2 起):`distro=bootc` 提交即拒,文案带重开条件
并指路 dd 通路。2026-11-07 复议的结论是目标场景错位——信创 OS 无 bootc
镜像,部署前置比 dd 重一个量级。

## 冻结面

qemu 全链轮(musl podman 跑 glibc 容器,podman #18398)、工件库 OCI
引用、CIDATA-via-mount。重开 = revert 门禁 + 从历史恢复契约校验,而非
重写;保留的 spec 形态见
[04-install-spec.md](../04-install-spec.md) §5.45。完整定案见 git 历史
(2026-11-07)。

## 重开条件

持有 OCI OS 镜像流水线的真实客户出现。
