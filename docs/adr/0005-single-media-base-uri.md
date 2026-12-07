# ADR-0005:MediaBaseURI 不拆旋钮,vMedia 不换协议

- **状态**:已定案(维持现状)
- **日期**:2026-11-20
- **出处**:09-roadmap.md 决策记录,2026-12-07 迁入

## 背景

`MAMMOTH_MEDIA_BASE_URI` 这一个 base 同时派生两个消费面:BMC 面的
media_uri(vMedia / rescue / probe,客户端是 BMC,管理网段)与安装器面
的 casper nfsroot(客户端是 dracut,装机网段)。部署须让同一 NFS 服务端
可达两段(内核 nfsd 导出 MediaDir 定案;nfsx 对华为 iBMC 不兼容,
[compat/huawei.md](../compat/huawei.md) §6;边缘节点只承担 PXE 的
dnsmasq / TFTP)。

## 决定

评估后维持现状:不拆旋钮(独立 nfsroot base),vMedia 不换协议。

## 依据

- 两消费面同根(同一 MediaDir 的不同子目录)、同协议(NFSv3)、同
  服务端,单导出面即同时满足;跨段可达 = 一次性路由配置(跨网段实测定案);
- 拆旋钮的收益仅限「两段异构 NFS 服务端」场景,成本 = 配置 / 文档 /
  测试面 +1;且 windows 通路 SMBShare 独立旋钮的先例确立了「协议不同
  才拆」的边界;
- HTTPS 直挂超出主力机型(iDRAC6/7/8、iBMC 6.41)能力面,进程内 NFS
  已实测否定。

## 归档说明

曾计入「已知缺口」属归档错位(2026-10-27 入册时性质为部署注意记账)。
部署操作与排障清单以 [operations.md](../operations.md) §4.7 为权威。
