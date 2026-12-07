# ADR-0003:不做官方 CLI / Terraform Provider

- **状态**:已定案(不做)
- **日期**:2026-11-07
- **出处**:09-roadmap.md 决策记录(roadmap 旧编号「下一阶段」第 14 项),
  2026-12-07 迁入

## 背景

竞品扫描曾立项:当时 MAAS / RackN 均有 Terraform provider,视为
API-first 产品的标配生态件。

## 决定

评估后不做。客户端面已由 MCP server + OpenAPI 契约覆盖,AI 调用方
(本项目的重点调用形态)走 MCP,IaC 调用方暂无真实需求;Terraform
provider 属独立仓生态工程,维护面 > 边际收益。

## 重开条件

IaC 化调用方真实出现。
