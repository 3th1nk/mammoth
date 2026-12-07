# 发行版支持矩阵(distro support matrix)

运行时事实源是 `GET /api/v1` 的 `distros` 字段(驱动注册表实时导出);
本页是与之同步的人读版与各发行版的实现注记。语义见
[06-install-pipeline.md](../06-install-pipeline.md) §5。

| 发行版 | 驱动 | 安装器 | 应答文件 | 保留分区 | 网络稳定选择器 | 状态 |
|--------|------|--------|----------|----------|----------------|------|
| Rocky/RHEL 系(Rocky 9/Alma 9) | `rocky9` | Anaconda | kickstart(`inst.ks=`) | **full**:`%pre` 漂移守卫 + `--onpart/--noformat` | MAC → 接口名在 `%pre` 安装期解析 | ✅ v0.1(PXE 真机闭环 2026-11-03,2288H,见 PXE 安装源注记) |

> **PXE 安装源注记(rocky9 系,2288H 真机 2026-11-03)**:库镜像(id 引用)经 PXE
> + kickstart 装机时,prepare 自动把 ISO 解包为免 token 共享树
> (`/netboot/store/<sha>/iso`),kickstart 的 `url` 命令与 inst.repo 均指向它——
> `image.id` 引用开箱即用,无需 nfs:// 源。**关键坑:anaconda 源解析里
> kickstart 命令优先于内核参数**——只把 inst.repo 指向池树而 ks.cfg 的
> `url --url=` 仍是引擎缓存路径时,packaging 照样死于 file:///media/...(真机
> 抓包:inst.repo 正确、packaging.log 仍报 Invalid URL)。修复点在 kickstart
> 驱动的 RepoCmd(nfs:// 源继续走 `nfs --server --dir` ISO 扫描,真机 6-9 分钟
> 全绿)。次级坑:minimal 介质 .treeinfo 首变体(BaseOS)是空壳(Packages 空),
> anaconda 解析到它即报同款错误——`EnsurePoolTree` 暂存 plain 池时执行
> `pinTreeinfoVariant` 锁定 [general] 默认变体并剔除空壳段;变体段**不要**
> 注入 arch 行(介质自身不带,注入反而破坏 9.3 的变体解析,真机复验)。
> **nfs:// 源降级为不推荐**:其 dracut 流(下载 1.6G ISO 入 tmpfs +
> loop-mount 取 stage2)在同一台 2288H 上首轮成功后连续多轮
> 「failed to setup loop device」循环直至 emergency(2026-11-03)——非确定性,
> 池树 HTTP 流(带重试)为推荐形态。
| **Rocky 10 / RHEL 10 系** | `rocky10` | Anaconda(**UEFI-only**,上游移除 Legacy BIOS) | kickstart(同 `rocky9` 方言) | **full**(同 `rocky9`,机制同源) | MAC → 接口名在 `%pre` 安装期解析 | ✅ 真机闭环(2288H) |
| **CentOS 7** | `centos7` | Anaconda 19.31(python2 世代) | kickstart(同 `rocky9` 方言) | **full**(同 `rocky9`) | MAC → 接口名在 `%pre` 安装期解析 | ✅ 真机闭环(2288H;大盘需独立 /boot,见注记) |
| **CentOS 8**(8.x,RHEL8 代;8.5.2111 验证) | `centos8` | Anaconda(RHEL8 代际) | kickstart(同 `rocky9` 方言,default 分支) | **full**(同 `rocky9`,机制同源) | MAC → 接口名在 `%pre` 安装期解析 | ✅ vMedia 真机闭环(2026-11-23,2288H,15 分钟六阶段全绿;验收采集含 util-linux 2.32 兼容两层修复,见 PXE 矩阵注记与 git log) |
| **银河麒麟 V11**(Server V11 2503) | `kylinv11` | Anaconda(现代代际) | kickstart(同 `rocky9` 方言) | **full**(同 `rocky9`,机制同源) | MAC → 接口名在 `%pre` 安装期解析 | ✅ 真机闭环(2288H;中文 NFS 路径全链路验证) |
| **银河麒麟 V10**(Server V10 SP3 2403) | `kylinv10` | Anaconda(RHEL8 代际 + NM 1.18) | kickstart(同 `rocky9` 方言) | **full**(同 `rocky9`) | MAC(渲染层带 NM 修复段) | ✅ vMedia 真机闭环(2026-11-21;netRepair v2 落地,2026-11-22 复验免干预,见下注记) |
| Ubuntu Server 22.04 | `ubuntu22` | Subiquity | autoinstall(nocloud seed) | **partial**:`keep: disk` 可用;`keep: partitions/preserve` 提交即拒绝 | netplan `match.macaddress` 原生支持 | ✅ v0.3 |
| Ubuntu Server 24.04 | `ubuntu24` | Subiquity | autoinstall(nocloud seed) | 同 ubuntu22 | 同 ubuntu22 | ✅ v0.3(真机复验 2026-10-29:routes 形态 netplan 落盘+全套凭据) |
| Ubuntu Server 26.04 | `ubuntu26` | Subiquity | autoinstall(nocloud seed) | 同 ubuntu22 | 同 ubuntu22;**netplan 弃 gateway4 用 routes 形态**(26.04 的 netplan 拒绝 gateway4) | ✅ 真机闭环 2026-10-29(静态+DHCP 双形态;接口名 eno1np0 为 26.04 新 scheme) |
| Debian 12 | `debian12` | debian-installer | preseed(`file=/cdrom/preseed.cfg`) | **partial**:`keep: disk` 可用;`keep: partitions/preserve` 提交即拒绝 | 无(netcfg 不按 MAC 选口,单接口) | ✅ 真机跑通 |
| 统信服务器 V20(UOS) | `uniontechos` | **anaconda 定制**(RHEL 系安装树:AppStream/BaseOS/isolinux,非 d-i) | kickstart(同 `rocky9` 方言) | **full**(真机复核 2026-09-19) | MAC → 接口名在 %pre 安装期解析 | **full(真机闭环 2026-09-19:虚拟介质 + PXE 双通路零人工)**;⚠️ **方言约束:仅图形前端可用**——text 模式(text 指令/inst.text)下 UOS anaconda 自动分区建出 FAT16 而非 swap 且 Finish 组崩溃,驱动已强制 graphical(见下方根因节) |
| **Windows Server 2019** | `windows2019` | Windows Setup(bootmgr,`/sources/install.wim`) | **unattend**(autounattend.xml 灌 boot.wim 根,startnet 显式启动时经 ramdisk 隐式发现) | **full**(wimboot 载体;前置=部署层 SMB 导出 `MAMMOTH_WINDOWS_INSTALL_SMB_UNC`,未配置提交即拒) | MAC → SetupComplete.cmd 按 Get-NetAdapter MAC 绑定(装后 SYSTEM 首登录前落地) | ✅ **真机全自动闭环(2026-09-21,2288H 十轮迭代:六阶段全绿,完成回调全自动到达,静态网 .215 按 spec 落网)**;**agent apply-image 通路亦真机闭环(2026-09-22,两段式方案 A:六阶段全绿,详见下方 agent apply-image 落地节)**;虚拟介质通路仍被 iBMC 6.41 固件缺陷封死(见下方 windows 节) |
| **Windows Server 2022** | `windows2022` | 同 windows2019(媒体形态版本稳定) | 同 windows2019 | 同 windows2019 | 同 windows2019 | ✅ **真机全自动闭环(2026-10-29,updated Oct 2026 零售 zh-cn:六阶段全绿,回调到达,静态网 .217 按 spec 落网;经 genisoimage -udf 重打包 + 树权限 go+rX + normalizeUNC 四层修复,详见下方 windows 节)** |
| **Windows Server 2025** | `windows2025` | 同 windows2019(26100 系) | 同 windows2019 | 同 windows2019 | 同 windows2019 | ✅ **真机全自动闭环(2026-10-29,updated Oct 2026 OEM zh-cn:六阶段全绿,回调到达,静态网 .218 按 spec 落网,setup 仅 ~13 分钟;OOBE 新增诊断数据页已由 ProtectYourPC=3 跳过)** |

## LVM 支持矩阵(storage.lvm,docs/04-install-spec.md §5.1.1)

| 方言 | 新建卷组 | keep:vg(重装保留) | 限制 |
|------|---------|--------------------|------|
| rocky9/10、centos7、kylin(UOS 同族) | ✅ anaconda `volgroup/logvol` | ✅ `--noformat --useexisting` | `/` 在 LV 上须有非 LV `/boot`(anaconda 强制);raid 卷可作 PV(该卷的 raid 行即 PV) |
| ubuntu22/24(autoinstall) | ✅ curtin `lvm_volgroup/lvm_partition`(rest LV 省略 size) | ✅ curtin `preserve`(VG/PV/LV 存在性校验) | software RAID 卷不能作 PV(curtin 无 md 配方) |
| debian12/13(preseed) | ✅ partman lvm 配方 | ❌ partman 无法采纳既有组 | 单 VG 单 PV 且 PV 必须是唯一安装目标(partman-auto 单配方);LV fs 走 netinst 白名单 |
| windows / agent | ❌ | ❌ | unattend/agent 无卷组语义,渲染期拒绝 |

装后核验:`vgs/pvs/lvs` 实测随任务上下文期望比对(缺组/缺 LV/挂载点不符 →
`INSTALL_LVM_MISMATCH`;采集缺 LVM 段 → `verify_ready_degraded` 降级)。未声明的
既有 VG 不受影响,装后可手动挂载(debian 需先补 lvm2 包)。

## 保留分区支持语义(SupportLevel)

| 级别 | 提交侧行为 | 渲染侧行为 |
|------|-----------|-----------|
| `full` | keep: disk / keep: partitions / preserve 全部受理(仍受快照命中校验) | 完整渲染 + `%pre` 漂移守卫 |
| `partial` | keep: disk 受理;keep: partitions / preserve → `SCHEMA_UNSUPPORTED_KEEP` 拒绝 | keep: disk 以"不进入存储配置"实现;渲染层二次拒绝 keep: partitions |
| `none` | 一切 keep → `SCHEMA_UNSUPPORTED_KEEP` 拒绝 | — |

`GET /api/v1` 返回示例:

```json
{
  "version": "1.0.0",
  "resources": ["credentials", "machines", "jobs", "tasks", "layout", "events"],
  "distros": [
    {"name": "rocky9",   "keep_partition_support": "full"},
    {"name": "rocky10",  "keep_partition_support": "full"},
    {"name": "centos7",  "keep_partition_support": "full"},
    {"name": "kylinv10", "keep_partition_support": "full"},
    {"name": "kylinv11", "keep_partition_support": "full"},
    {"name": "ubuntu22", "keep_partition_support": "partial"},
    {"name": "debian12", "keep_partition_support": "partial"},
    {"name": "uniontechos", "keep_partition_support": "full"}
  ]
}
```

## 实现注记

### rocky9(kickstart)

- 应答文件:`ks.cfg`(task-token URL 经 `inst.ks=` 注入);
- 网络:`%pre` 钩子运行时解析 MAC → 接口名,生成 `network` 行(bond slaves 按 MAC);
- 保留分区:`%pre` 漂移守卫逐分区比对 sysfs start/size 扇区与 blkid UUID,
  漂移即回报 `LAYOUT_DRIFT` 并终止安装;preserve 分区 `--onpart --noformat`;
- 完成回报:`%post` 末尾 curl 完成回调。

### rocky10(kickstart,UEFI-only)

- **介质形态**:RHEL10 上游移除 Legacy BIOS——ISO 无 isolinux,El Torito 的
  BIOS 项为占位(`images/eltorito.img`),UEFI 走 appended ESP 分区;
  `builder` 新增 rhel10 布局族:**全量重打包**(as_mkisofs 的 interval 引用
  源 ISO,构建时源在本机即可复现),grub 条目用原生 `linuxefi/initrdefi`,
  卷标原样保留(efiboot.img 的 grub 按卷标搜索配置);
- **BIOS 机器不可装**(上游立场一致):该机型只有 UEFI 固件时无影响;
- EnsureISO:`nfs://` 等 URI 的路径在本机文件系统存在时直接使用
  (单机部署 mammoth 与 NFS 导出同机的零拷贝路径);
- 其余(kickstart 语法/keep/网络)与 rocky9 同源。

### centos7(kickstart,老 anaconda)

anaconda 19.31(python2 世代)+ util-linux 2.23 的四处方言差异,均已内建:

- **grub 命令**:UEFI 的 grub 2.02 无 `linux` 命令——selective 布局的
  grub.cfg 统一用 `linuxefi/initrdefi`(Rocky 9/10 原生配置同款,
  BIOS 链的 isolinux.cfg 不受影响);
- **syslinux 模块**:syslinux 4.x 无 `.c32` 模块(isolinux.bin 自含 ldlinux),
  选择性提取时 `.c32` 为可选件,缺失即跳过;
- **hostname**:`network --hostname=` 不渲染(解析器世代风险,且 rocky9
  真机已证不可靠),主机名由无条件的 %post `/etc/hostname` 直写承载;
- **根分区在线扩容安全网不渲染**(`RootExtensionSupported=false`):
  util-linux 2.23 的 sfdisk 不能操作 GPT,一段注定失败的脚本会把装完的
  系统拖成 fatal——渲染期显式 size 已精确建满盘,512MB 余量留在盘尾
  (无害);
- **大盘布局要求(提交侧注意)**:>2TiB 卷上 blivet 强制 boot 文件系统
  位于前 2TiB——`/` 直接占满整盘会被拒(storage checks 退交互),
  **需声明独立 /boot(1G 级)+ / rest**;ESP 用 `--fstype=efi`(渲染层
  已自动映射)。

### kylin(银河麒麟服务器)

**V11 2503(✅ 真机闭环,2288H)**:现代代际 anaconda + 新版 NM,走标准路径
(early `ip=` 内核参数 + MAC 解析接口名,零 workaround),六阶段一次闭环。
**中文 NFS 路径全链路验证通过**:`inst.repo` 内核参数与 kickstart `nfs`
命令中的 UTF-8 中文目录(grub/isolinux 配置透传 → dracut → anaconda NFS
挂载)均正常,安装源正确识别——中文目录本身不构成障碍。

**V10 SP3 2403(✅ 真机闭环,2026-11-21;netRepair v2 后免干预,2026-11-22 真机复验)**:V10 的 NM
为 1.18 世代,对"initramfs 已配置过的设备"打运行态 **strict-unmanaged** 硬性
标记,而其 payload 又以 NM 状态为网络判据——**死锁**:自动安装停在 text 概要
的 Network spoke(`6) [!] Not connected`)。

**2026-11-21 现场逐层实证(2288H,TTY2 shell)**:dracut 按 boot 参数
`ip=192.168.1.221::…::m0:none` + `ifname=m0:<MAC>` 的静态配网**本身成功**
(m0 UP、`.221/24`、默认路由全在),但 NM 对该口打 strict-unmanaged
(`GENERAL.REASON: 0 (No reason given)`,`IS-SOFTWARE: no`);`/etc/NetworkManager`、
`/run/NetworkManager`、`/usr/lib/NetworkManager`、`/var/lib/NetworkManager`
四处**均无 unmanaged 黑名单配置**(非配置源,是 NM 运行态对"非 NM 配置的
已配置设备"的内建策略);`nmcli general reload`、`nmcli device set managed yes`、
`systemctl restart NetworkManager` 全部无效;文本 hub 按 `b` 被拒(spoke 未完成)。
**现场解 = `rmmod i40e && modprobe i40e` 重枚举设备**:unmanaged 标志随旧设备
消亡,dracut 改名规则自动恢复 `m0`,NM 读 `ifcfg-m0`(静态 profile)激活
connected → 安装继续,508 包全部装完 + `%post` 完成回调,六阶段全绿
(`job_a7d1db1792ae`,k10-1121,.221 在线,verify_ready 带内过)。

**渲染层 netRepair 段(%pre 修复 anaconda 写坏的 ifcfg:`HWADDR50:…` 缺
`=`、UUID 段错位,再重新托管)治不了这个**——修复对象错了:病根不是 ifcfg
畸形,而是 dracut 静态网本身诱发的 NM 运行态标记。
**根治修复已落地(netRepair v2,`f98b287`,2026-11-22)**:在原 %pre 段上
扩展——先修 ifcfg 畸形,再 `rmmod`/`modprobe` 网卡驱动**重枚举设备**(现场
实证的唯一有效解:unmanaged 标志随旧设备消亡,dracut 改名规则恢复 `m0`,
NM 读 ifcfg-m0 自行激活),等 rename 后 connect 兜底;全步骤容忍失败,最差
落到原本就会到达的交互汇总。渲染 **kylinv10-only**(其余 kickstart 发行版
NM 代际新,不种该标记)。「去 dracut 静态网」初案放弃——PXE 载体下 dracut
无网则 anaconda 拉不了远程 kickstart(inst.ks=http 鸡生蛋),boot 参数保持
不变;ubuntu/autoinstall 通路的 `ip=`(casper 早期依赖)同样不动。裸
`ip=dhcp` 回退则死在更早:dracut 阶段挂中文 NFS 路径失败(emergency shell)。
**真机回归(2026-11-22,`job_b0bcf7ebcdd8`,k10-1122 在线)**:与上轮卡死
场景同构(vMedia + 静态 .221@97 口)**完全无人值守**,anaconda 自动过
network spoke 直达 %packages,六阶段全绿——免 TTY2 交互实锤。
**当前交付形态**:vMedia 真机全绿且免干预。V11 镜像零 workaround(推荐)。

### ubuntu22(autoinstall)

- 应答文件:nocloud seed(`meta-data` + `user-data`),载体决定送达通道:
  - **vMedia**:seed 烘进重建 ISO 的 live rootfs 内嵌 seed 目录
    (`/var/lib/cloud/seed/nocloud/`,squashfs 重排)——cloud-init 的
    seed 目录查找是两形态数据源都走的通道,零网络依赖;
  - **PXE/casper**:seedfrom 走引擎 HTTP 答案目录
    (`ds=nocloud-net;s=http://<engine>/render/<token>/`,2026-10-28
    真机六阶段闭环)。能 NFS 挂起 live 根就证明引擎 HTTP 可达,
    同栈无额外依赖;
  - **cloud-init 24.2 语义边界**(源码实证):DataSourceNoCloudNet 的
    seedfrom 白名单只有 http(s)/ftp(supported_seed_starts),`file://`
    必拒("Seed from … not supported");`file://` 只有本地 nocloud 形态
    支持。kernel args 里的 `file:///cdrom/` seedfrom 在 vMedia 形态从未
    承载过语义(seed 目录兜底),勿再沿用;
  - casper NFS-root 形态下树根(= 介质根)会被 casper `mount -o move`
    进 live 根(initramfs 05mountpoints),`/cdrom` 可见性本身不是坑。
- 网络:netplan(cloud-init network-config v2),bond slaves 用 `match.macaddress`;
- 存储:curtin storage config(disk→partition→format→mount 链);
  keep: disk = 该盘不进入 curtin 配置;
- 完成回报:`late-commands` 末尾 **python3/urllib** POST 回调(subiquity 环境
  无 curl/wget);
- **一切访问供给在安装期完成**(真机教训:first-boot cloud-init 读不到 seed,
  静默失效)——root 口令(chpasswd)、authorized_keys、PermitRootLogin、
  hostname 全部经 `late-commands`/`curtin in-target` 落盘;
- 显式 `shutdown: reboot`——否则 subiquity 在 curtin 完成后停滞不重启;
- root 口令:留空 = 安装期随机生成(经任务事件一次性下发);
- PXE 载体排障入口见 [patterns P3](patterns.md)(分号投毒)与
  [patterns P6](patterns.md)(seed 拉取判据/串口观测)。

### debian12(preseed)

- 应答文件:`preseed.cfg` + `run/mammoth/{pre,post}-install.sh`,全部烘入 ISO 根,
  经 `file=/cdrom/preseed.cfg` 离线加载(d-i 将引导介质挂在 /cdrom);
  语言/键盘问题发生在 preseed 加载**之前**,以内核参数形式早期预置
  (`debian-installer/locale` / `keyboard-configuration/layoutcode`——d-i 内核参数
  天然是 preseed 键值);
- 介质形态:netinst 必须全量重打(d-i 从 ISO 的 pool//dists/ 读包),builder 探测
  `/install.amd`(兼容 `/install`)后走 casper 同款全量重打路径;
- 存储:`partman-auto/expert_recipe`(声明分区顺序即落盘顺序,esp → `method{ efi }`,
  swap → `method{ swap }`,grow → max=10⁹ MB 由 partman 截断);
  keep: disk = 该盘不成为 `partman-auto/disk` 目标;
- **方言限制(渲染期拒绝,表现为 RENDER_FAILED)**:bond/vlan/多条静态(netcfg 单接口
  且不按 MAC 选口)、软件 RAID(partman md 配方未接)、多安装目标盘(partman-auto 单盘)、
  xfs(netinst 是否携带 partman-xfs 未验证,白名单 ext2/3/4、vfat/fat32、swap);
- 完成回报:`preseed/late_command` 执行 `/cdrom/run/mammoth/post-install.sh`,
  busybox `wget --post-data` 上报(d-i 环境无 curl;**部署需 http**,busybox wget 的
  TLS 受限);pre_install 挂 EXIT failtrap,失败即回报阶段名;
- root 口令:`passwd/root-password` 明文(与 kickstart/ubuntu22 同语义,一次性随机);
- 注意:UOS Server V20(1050a)经 ISO 实测为 **anaconda 定制安装器**
  (RHEL 系安装树),已改归 kickstart 方言(见 `uniontechos` 行与
  docs/compat/huawei.md),不在本 preseed 包内。

### ubuntu d-i(legacy) 支持决策:不主动支持

**决策(2026-09)**:不为 ubuntu 的 debian-installer 镜像(18.04 server ISO /
mini.iso)提供驱动支持。

- **上游已封存**:Ubuntu Server 自 20.04 起弃用 d-i,不再发布 d-i 版 ISO,
  mini.iso 构建同样停更;最后一个版本 18.04 标准支持已于 2023-05 EOL
  (仅 ESM 延续至 2028)。
- **20.04+ 无对应镜像**:ubuntu 批量装机的加速正道是 PXE + live(网络拉
  squashfs,较虚拟光驱快一个量级,roadmap M6),而非回退 d-i;ubuntu 方向
  优先投入 24.04 兼容性验证(subiquity/autoinstall v1 主线,预计现有驱动
  直接可用)。
- **重评估触发条件**:存量 18.04 机器出现批量纳管/重装需求时。

**如需适配的技术方向**(低成本,预计 ~1 天 + 一轮真机验证):

- **方言复用**:18.04 的 d-i 与 debian 12 同源——preseed 键、partman
  expert_recipe、`preseed/late_command`(busybox wget 回调)基本通用,即
  `debian.New("ubuntu1804")` 级别的变体注册,无需新驱动;
- **布局探测**:ubuntu d-i ISO 的内核目录为 `/install`(非 install.amd),
  `builder.debianInstallDir` 的候选列表已包含 ✅;注意 ubuntu live-server
  也含 `/install/`,探测顺序必须保持在 casper 之后(现有实现已如此);
- **需核对的差异点**:ubuntu 仓库/apt-setup 键的措辞差异、18.04 d-i 版本的
  partman 组件行为、ESM 源(若目标机依赖)的 mirror 配置;
- **风险**:绑定一个上游停止演进的安装器,后续无人修复——变体需在文档与
  capabilities 中如实标注支持边界。

### uniontechos 根因已定位并修复,真机已闭环(2026-09-18 qemu 复现 → 2026-09-19 真机零人工闭环)

- **现象(历史)**:全自动 kickstart(安装树/包/分区/网络全部正确,489 包
  安装完成)下,UOS 定制 anaconda(33.16.4.15)在 Finish 阶段崩溃:
  `dasbus.error.DBusError: max() arg is an empty sequence`(task_proxy.Finish);
  bootloader/eula/user 注入等 kickstart 参数层试验均无法绕过——因为真正的
  变量根本不在 kickstart 内容里。
- **根因(2026-09-18 qemu 五轮对照 + stage2 源码定位,代码级实锤)**:
  UOS 定制 anaconda 的 bootloader 模块在 resume= boot-arg 任务里
  `max(swap_devices, key=...)` **无空序列保护**——守卫条件写作
  `if blivet.arch.is_x86() or blivet.arch.is_loongarch() and swap_devices:`,
  运算符优先级使空列表检查永不生效(≡ `if is_x86():`)。**x86 + 安装结果
  无 swap 分区 = Finish 任务组必崩**("max() arg is an empty sequence" 从
  Storage 模块经 dasbus 传回 UI 的 task_proxy.Finish)。五轮矩阵:
  | ks 形态 | 显示模式 | 安装结果 swap | 结论 |
  |---------|---------|---------------|------|
  | 手写 autopart | 图形(SATA/USB 两轮) | 0x82 4G | ✅ 全绿(装后自举) |
  | mammoth ks(显式分区) | text | 无 | ❌ 崩(与真机同栈) |
  | 手写 autopart + inst.text | text | **0x06 FAT16(非 swap!)** | ❌ 崩 |
  | mammoth ks(显式分区) | 图形 | 无 | ❌ 崩(证伪"仅 text") |
  - 载体无关:SATA / USB CDROM(iBMC 虚拟介质形态)结论一致;
  - 历史排除试验失效的原因:真机恒为 text 模式(mammoth 引导参数硬编码
    `inst.text`),全部试验都在"无 swap 崩溃"下跑,变量无效;
  - 附带发现:**text 模式下 UOS autopart 产出 FAT16 而非 swap**(图形模式
    同 ks 产出 0x82)——text 前端本身也不可靠;
  - 代码位置:stage2(rootfs.img)内
    `usr/lib64/python3.6/site-packages/pyanaconda/modules/storage/bootloader/base.py:737`;
  - 证据:scripts/uos-dev/(qemu 复现 rig),traceback 存档于运行目录
    anaconda-crash-traceback.txt。1050a(md5 da805754…8641,与真机同版)。
- **修复(kickstart 驱动 dialect 层,回归钉
  `TestRenderUniontechosRunsGraphical`)**:
  1. **无 swap 自动补齐**:spec 未声明 swap 时追加
     `part swap --fstype=swap --size=2048`(直击 max(swap_devices) 崩溃点;
     用户已声明 swap 则原样尊重);
  2. **uniontechos 固定 graphical、引导参数去 `inst.text`**:text 模式下
     UOS autopart 连 swap 都建错(上表第 4 行),graphical 是经验证的可靠
     路径;家族其余成员保持 text(rocky9/kylin text 真机跑通,行为不变)。
- **真机闭环(2026-09-19,2288H V5 / iBMC 6.41,虚拟介质)**:六阶段全绿
  **零人工干预**——无人值守首启 + SSH 凭据直通(hostname uos-2288h)+
  swap sda4 2G 激活 + 分区与 spec 一致(EFI 512M/boot 1G// 3.6T)。**真机
  首验暴露并修复了两层 qemu 未覆盖的缺陷**:
  1. 装机网络:机房无站点 DHCP + 双口 LOM,`ip=dhcp` 的 dracut DHCP 落在
     未插线的 eno2 上,ks 永远拉不到——spec 声明静态网络(MAC 钉 eno1 +
     池段地址)即解(三层寻址策略既有语义,装机期与装后一致);
  2. swap 预算(首次修复的真机回归):`part swap` 追加在主 ks 体(无
     --ondisk、不计 growSizeMB),显式容量场景总请求超盘 ~1.5G,anaconda
     "Unable to allocate requested partition scheme" 落回交互 hub(qemu
     测试盘无容量走 --grow 兜底,未暴露)——swap 注入 boot 盘分区列表
     头部、随行生成 --ondisk/$Dn 且计入 grow 预算即解(f951f98);
  - 附带:介质目录迁 /data(18G 的 / 放不下 8.2G ISO 拷贝;nfs:// 源
    EnsureISO 会落本地);水位闸显示错误顺修;1050u2a 的 33.19 anaconda
    在 qemu TCG 下 Storage 模块 600s 启动超时,qemu 不可筛。
- **恢复路径**:~~真机复验~~ **✅ 已闭环(虚拟介质 + PXE 双通路)**;
  复验口径改定(2026-09-19):1050u2a 同代增量验证价值低,目标改为
  **UOS 当前最新发行版 ISO**(等官方渠道到位,双通路各一轮 API 提交)。
- **⚠️ 长期方言约束(已由驱动强制,人工排查/手写 ks 时必须遵守)**:
  uniontechos **只能用图形前端**(`graphical` 指令、内核参数**不得带
  `inst.text`**)。text 模式两处已证实的坑:①Finish 任务组
  `max(swap_devices)` 空序列崩溃(UOS 定制 bootloader 模块的运算符
  优先级笔误,与 swap 是否存在无关地恒崩);②autopart 在 text 前端下
  建出 0x06 FAT16 而非 swap(五轮矩阵第 4 行)。qemu 复现见
  scripts/uos-dev/;若未来有人提议"headless 场景换 text 模式",先读
  本节与该矩阵——UOS 的 text 前端在 33.16 定制版上是坏的。

### 新增发行版

实现 `render.OSDriver`(六个方法)+ 注册一行,编排层零改动:
`Registry.For(distro)` 路由、`KeepPartitionSupport()` 进入提交门禁与矩阵导出。

### PXE 网络引导(M7,boot.strategy=pxe)

| 发行版 | PXE 支持级 | 说明 |
|--------|-----------|------|
| rocky9(5.14) / centos7 / kylinv11 | full | anaconda/dracut 内核对网络引导原生;`inst.repo=nfs:` 安装源复用 MediaBaseURI 的 NFS 导出,`inst.ks=` 走 HTTP,与 ISO 通路零差异。**rocky9 同固件实测绿(2026-11-24,2288H,job_797a0af706c4,六阶段全绿;固件日志实证 iPXE 经 LINUX_EFI_INITRD_MEDIA_GUID/LoadFile2 交付 initrd——≥5.7 内核可读,≤5.6 不可读)**——与 kylinv10/centos8 的 RHEL8 代死结对照,内核版本边界钉死:≥5.7 内核 iPXE 交付正常,≤4.19 走 vMedia |
| kylinv10 | ⚠️ 固件条件(2026-11-23 实测,2288H iBMC 6.41/BIOS 8.20) | RHEL8 代内核(4.19)。该机固件的 UEFI iPXE initrd 交付死结:HTTP 取回完整 initrd 后内核 EFI stub 拿到空 ramdisk,开机数秒 panic 于 `prepare_namespace`(unknown-block(0,0));initrd 先行顺序亦无效,≥5.7 内核(ubuntu24)同链路全绿。**kylinV10 装机请走 vMedia**;驱动 `pxe_support` 的诚实标注见引擎侧待办(控制台卡片仍显示双介质,与实测不符) |
| centos8 | ⚠️ 机制 full,真机待验证 | RHEL8 代内核(4.18)。**固件注记(2026-11-23,2288H iBMC 6.41/BIOS 8.20 真机)**:该世代的 UEFI iPXE 引导在本机型固件上存在 initrd 传递死结——iPXE 经 HTTP 取回完整 initrd 后,内核 EFI stub 拿到空 ramdisk,开机数秒即 panic 于 `prepare_namespace`(unknown-block(0,0));initrd 先于 kernel 行(社区经典顺序)亦无效,≥5.7 内核(ubuntu24)同链路全绿——疑与内核 initrd 交付协议(LoadFile2 vs boot_params)代际相关,属固件/iPXE 层缺陷,引擎侧不可修。**RHEL8 代(centos8/kylinv10 等)装机请走 vMedia**;PXE 保留给 ≥5.7 内核发行版与后续固件/iPXE 版本复验。另:该轮同时实证 shim→grub 链两处真缺陷已修(TFTP tsize-OACK 对 grub/SNP 阶段会话致死的分型、grubnet 前缀缺 `.mod` 模块文件——见 git log 2026-11-23 三提交) |
| uniontechos | full(**真机复核 2026-09-19**,2288H 零人工闭环,~6 min:NFS 线速 vs 虚拟光驱 35 min) | 同 kickstart 家族机制(shim 链 + per-MAC cfg + `inst.repo=nfs:`);装机期静态网内核参数(ifname 钉 MAC)与虚拟介质轮共用 |
| rocky10(UEFI-only 媒体) | full | 引导文件同为 `images/pxeboot/*`,UEFI 侧无虞;BIOS 引导上游已移除(镜像 UEFI-only),不做 BIOS PXE。驱动声明 `FirmwareUEFIOnly`,派给观测为 BIOS 固件的机器在提交期即被 `SCHEMA_FIRMWARE_MISMATCH` 拒绝(不阻塞同批其他机器) |
| ubuntu22/24 | full(**真机闭环 2026-09-17**,2288H:22.04 零人工重装 + 24.04 重装+重启自举+SSH 钥匙直通) | casper kernel/initrd 从 ISO 提取;**NFS squashfs 源**——ISO 解包至共享池树,casper `netboot=nfs nfsroot=` 挂载 live root,不做整 ISO 进内存(4GB 级 tmpfs 写满教训);nfsopts 强制 `tcp,v3`(klibc nfsmount 默认 UDP,现代 nfsd 无 v3/UDP);`BOOTIF=01-<mac>` 按 MAC 钉设备(udev 改名致 ipconfig 打空);内核参数分号转义(GRUB 把 `;` 当命令分隔符,`ds=nocloud-net;s=` 之后参数全丢);spec 静态网络翻译为 ip= 内核参数(site-DHCP 共存环境 mammoth 不做地址权威);**qemu 实测注记**:casper NFS 语法为 `boot=nfs nfsroot=host:/path`(冒号必需);macOS nfsd(UDP-only)不可作验证宿主,真机 Linux nfsd 无此限制 |
| debian12/13 | full(**真机闭环 2026-09-17**,debian13 trixie,2288H:零人工六阶段全绿、重启无人值守自举) | **载体 = d-i 官方 netboot.tar.gz**(`MAMMOTH_PXE_DI_NETBOOT`;ISO 自带 initrd 为 cdrom flavour,网络上不可用);**安装源 = ISO 解包为签名 HTTP 池**(mammoth 池钥匙重签 Release,armor detached;钥匙经 mammoth-key deb 随 debootstrap 进 target——trixie 无 apt-udeb,apt-setup 的 verify 在 chroot /target 跑),preseed mirror 指向池——离线语义保持,不上游镜像;装后收尾:池行显式 signed-by、容忍配置清除、update-grub 兜底;**实测注记**:netinst 池裁剪 netboot 专用 udeb(kernel-modules-di 等),纯 ISO 池需 archive 补齐(fill-udebs 机制);netcfg 走内核参数(preseed/url 在 netcfg 后加载);by-hash 货栈需回填(ISO 声明 Acquire-By-Hash 却不带货栈) |

实现注记:

- 引导项按机器**全部 NIC MAC** 注册(spec 网络声明的 match.mac 叠加);
  固件从哪个口引导属固件行为;
- 引导链:undionly.kpxe(BIOS,依赖网卡 UNDI)/ UEFI x64 走 shim+grubnet
  (shimx64.efi → grubx64.efi,Microsoft/Debian 签名,**Secure Boot 已支持**);
  UEFI arm64 仍用 ipxe-arm64.efi(未签名,Secure Boot 待后续);
- Secure Boot 签名信任:RHEL 系(rocky9/rocky10/centos7)kernel 签名已被
  Debian shim 信任(真机 2288H 闭环实证);kylin/uniontechos 国产发行版
  待验证(签名证书可能不在 Debian shim 信任列表);
- ramdisk 探针(`probe=ramdisk boot=pxe`):alpine 引导树 + probe overlay
  以第二段 cpio 追加进 initramfs(kernel 支持串联 cpio 段,同 early
  microcode 机制);modloop 经 `modloop=<http-url>` 提供——该参数与拼接段
  在 qemu harness(scripts/pxe-dev)验证,真机已 succeeded;
- qemu 与 `netdev user` 的内建 DHCP 不可用于 proxyDHCP 验证(slirp 的
  DHCP 在 qemu 进程内,宿主收不到广播)——harness 用 Linux bridge +
  dnsmasq 作真 DHCP(只分地址,不配 dhcp-boot),见 scripts/pxe-dev/README。

## Windows(v1.x:wimboot-over-PXE 主线 + 虚拟介质,UEFI-only)

> 2026-09-19 启动。选型依据:Windows 官方单一完整 ISO(Standard/Datacenter ×
> Core/Desktop 同盘,装时按 /IMAGE/NAME 元数据选 SKU),无 Linux 式轻量 netboot;
> 推荐裸金属默认 **Standard Core**。2019 真机闭环(2026-09-21,wimboot
> PXE 通路);**已注册 windows2016/2019/2022/2025 四代构造变体**
> (2026-10-28,unattend 形态版本稳定;2019 之外的首轮装机按镜像契约节
> 核对差异)。

### 镜像契约(2026-10-28 明示;换镜像先读这节)

- **SKU 契约**:unattend 按 `/IMAGE/NAME` 选镜像,驱动默认 =
  `Windows Server <year> SERVERSTANDARDCORE`(year 由 distro 名参数化:
  windows2016/2019/2022/2025 均已注册;**ServerStandardCore = 无桌面的
  Server Core,裸金属默认;Datacenter/带桌面形态在同一 ISO 里,是别的
  /IMAGE/NAME,不是别的媒体**)。
- **各代际 /IMAGE/NAME 实表**(大小写即媒体原样,匹配大小写不敏感、
  子串语义,镜像顺序跨媒体不稳定——按名匹配、不按 index):
  | 代际 | install.wim 镜像名形态 |
  |---|---|
  | 2016 | `Windows Server 2016 SERVERSTANDARDCORE` / `…SERVERSTANDARD` / `…SERVERDATACENTERCORE` / `…SERVERDATACENTER` |
  | 2019 | 同形态(零售与 **Eval 完全一致**,17763 Eval ISO 真机实测 2026-10-28) |
  | 2022 | 同形态(**实查确认 2026-10-28**:20348.1787 updated Oct 2026 零售 zh-cn,Index 1 = SERVERSTANDARDCORE) |
  | 2025 | 同形态(**实查确认 2026-10-28**:26100.1742 updated Oct 2026 OEM zh-cn,Index 1 = SERVERSTANDARDCORE;媒体根含 `provenance/` 目录为 OEMRET 渠道特征) |

  > **结构校验注意**:`updated Oct 2026` 快照媒体的 **ISO9660 层是 3 文件桩
  > (El Torito 引导),主文件系统是 UDF**——p7zip 16.02(CentOS 7 系)
  > 只能看到 3 files + "data after the end of archive" 的 warning,会误判
  > 为损坏;正确验证 = `mount -o loop,ro -t udf` 挂载后直接读
  > `sources/install.wim`(wimlib info)。2022/2025 两份 updated 媒体均按
  > 此法实查通过(2026-10-28)。
- **非标准媒体**(自建镜像/云导出/Essentials 独立 ISO):/IMAGE/NAME 形态
  不同,用 **`image.windows_image_name`** 显式覆盖(InstallSpec.image,
  大小写不敏感子串匹配;不写 = 驱动默认)。匹配失败时错误信息回显媒体
  实际镜像清单,照抄一个到覆盖字段即可。
- **除镜像名外的真实差异**(换镜像时的核对单):
  1. **激活语义**:Eval 介质内置 Eval 密钥(180 天,装机无感);零售
     Volume 走 ei.cfg 空密钥(KMS client 形态,激活属交付层)。
     密钥页两种媒体都跳过(2026-09-21/10-28 真机实证)。
  2. **语言**:装机期 `sources/lang.ini` 自动探测,映射表现有
     **zh-cn / en-us** 两行(`mediaLocaleTable`);其他语言的介质会回落
     zh-CN 且 unattend 值媒体可能不携带(setup 语言页有弹出风险)——
     新语言介质需扩表(驱动 windows.go,一行一条)。
  3. **代际行为**(接入新代际的真机核对点):WinPE 自带 curl 从 1809 起
     (2016 的 WinPE **无 curl**,startnet 诊断回传腿会静默失败——诊断
     段仍落 Z:\diag,经 SMB 可捞);防火墙默认拦入站 ICMP/ping(装后
     "ping 不通"是观测假象不是故障);boot.wim 的 Boot Index 形态
     (wimBootIndex 按 `Boot Index:` 取,缺失回退 2,已宽容)。
  4. **渠道**:Eval / 零售 / MSDN 的 ISO 同形可用;**云导出形态
     (Azure Marketplace VHD 等)不是 El Torito ISO,wimboot 载体不适用**,
     若 /IMAGE/NAME 特殊只能配 `image.windows_image_name` 走定制介质。

**形态与机制**:

- **驱动** `internal/render/windows`,`windows2019`(2022 后续为构造变体);产物两件:
  `autounattend.xml`(媒体根,Setup 原生发现,KernelArgs 为空)+ `mammoth/SetupComplete.cmd`。
- **Builder**:新布局家族 `windows`(识别 `/sources/install.wim`)。`rebuildPatchedISO`
  的 El Torito 重放自动保真 etfsboot/efisys 引导记录;补充 `-udf -iso-level 3`
  (install.wim >4GiB,UDF 是承重墙);`patchBootConfigs` 空操作(bootmgr 无参数可打)。
- **完成回调**:SetupComplete.cmd 经 **wimlib** 注入 install.wim 全部镜像索引
  (`/Windows/Setup/Scripts/SetupComplete.cmd`)——Windows 的 late-commands 对应物:
  SYSTEM 身份、首登录前、网络栈已就绪。内容=完成回调 POST(PowerShell
  Invoke-WebRequest)+ 声明式静态网络(按 Get-NetAdapter MAC 绑定 New-NetIPAddress/
  Set-DnsClientServerAddress;安装期无网络契约,装后落网即 ubuntu late-command netplan
  的同型)。verify 阶段零改动:未配 SSH 凭证时完成回调即验证面(既有语义)。
- **分区**(UEFI GPT):ESP(声明则用其大小,未声明自动补 300MiB)+ MSR 16MiB(mammoth
  自动插,spec 不可见)+ spec 其余分区(ntfs/fat32;Grow 仅限末分区→Extend);
  InstallTo=OS 分位。BIOS/MBR 布局 v1 不渲染。

**v1 边界(显式拒绝,不静默重释)**:PXE none(WinPE 链挂 v1.x)、keep none、
RAID 拒绝、bond/vlan 拒绝、非默认路由拒绝、FirmwareSupport=uefi_only
(渲染面是 ESP+MSR 形态,BIOS 机提交即拒)。SKU 固定 SERVERSTANDARDCORE。
**用户脚本已落地(2026-09-23,座位有界)**:post_install = task.json 承载 +
引擎 ps1 托管编排(网绑后逐段执行、首个失败即停并路由进完成回调
status=failed、`mammoth-scripts.done` 哨兵吸收双执行,两通路统一);
pre_install = setup 通路 WinPE RunSynchronous 座位(限 cmd+inline,介质
`mammoth/pre-<n>.cmd` 盘符扫描定位,失败中止 setup 无回调 →
INSTALL_TIMEOUT);agent 通路 pre_install 拒(装前运行时是 busybox agent
——Linux 语义);完整座位/失败语义见 docs/04-install-spec.md §5.3。
qemu 验证待跑;真机回归随 windows 通路下一轮。

**qemu 已验证(2026-09-19/20,TCG)**:OVMF→bootmgfw→WinPE 引导链、autounattend
被完整受理(WillShowUI=OnError 下零交互 UI)。**真机教训(2026-09-20)**:Server 2019
的 Setup 要求 UserData 内 **<ProductKey> 元素存在**(空 Key + /IMAGE/NAME 选 SKU),
缺失即弹 "无法从无人参与应答文件读取 <ProductKey> 设置" 中止——已修复并 golden 钉住。
TCG 全装挂机因固件交互窗口(UEFI Shell→bootx64→press-any-key→BCD 菜单)的定时
盲发不可靠,收口于应答受理层;装机闭环与 SetupComplete 回调验证并入 2288H 真机窗口。
**待真机** → **真机定案(2026-09-20)**:2288H(iBMC 6.41 + BIOS 8.20)的
虚拟介质 UEFI 引导对 windows 介质**固件级失败**——原版 2019/重打包 2019/
原版 2022、NFS 服务端挂载/KVM 客户端重定向、Once/Continuous 全灭
("EFI USB Device (Virtual DVD-ROM VM 1.1.0) boot failed."),而同通路
alpine 270M ×4 与 UOS 8.2G 均正常引导(大小无辜)。装机代码面全部就绪
且经 qemu 应答受理层验证,瓶颈仅在固件;全装闭环与 SetupComplete 回调
验证**等 workaround**(物理 USB / iBMC 升级复验 / builder 增 Ventoy 式
grub 链式引导,详见 compat/huawei.md windows 虚拟介质节)。
LSI SAS3508 inbox 驱动验证随闭环一并推迟(预期不变:2019 有 inbox
MegaRAID 驱动;iBMC 6.41 虚拟介质挂 5GB ISO 已实证可行,2022 5.5G 同)。

**通路路线决策(2026-09-20,定案)**:对照行业三派——①WinPE 走网络
(WDS/MAAS 式,或 iPXE wimboot 从 HTTP 喂 bootmgfw/BCD/boot.sdi/boot.wim
四件套);②Linux 侧 apply-image(wimlib apply + hivex 预烤 BCD +
unattend 落 Panther,MAAS-adjacent/Tinkerbell-adjacent 学派);③介质侧
修复(Ventoy 式 grub 链载,prosumer 世界实证充分但非 provisioning 主
航道)——定策:**v1.x 主线 = windows PXE 载体直接落 wimboot-over-HTTP**
(4 件套 builder 全可提取;网络引导绕开 El Torito,顺带根治 iBMC 6.41
这类固件缺陷,外部 DHCP+TFTP 逃生门即其投递载体;wimboot 为 ipxe 项目
GPL2 组件,按 shim/grub 的 fetch-and-pin 先例纳管);**终局 = agent
apply-image**(复用已实证的 agent 引导与声明式落盘,SetupComplete/回调
面零改动,不背各家 BMC 的 CD 怪癖);**Ventoy 式降级为可选介质侧实验**
(一次重打包即可验证本固件认不认 grub 链载,认了算白捡缓解)。原版
windows 介质的隐匿 El Torito(Ldsiz=1)在此固件必死,重打包规范化条目
同死,故介质侧任何方案以"先引导成功"为验收,不预设。

### wimboot-over-PXE 落地(2026-09-20,v1.x 主线兑现)

**载体形态(`internal/render/windows` + `internal/builder/wimboot.go`)**:
wimboot 载体的**投递链已 qemu 实证闭环**(iPXE → wimboot → bootmgfw → bootmgr
→ WinPE 桌面),但 **PXESupport 保持 none**——install 源未落地(见下)。
与 Linux 方言的"内核+initrd+独立安装源"三件套不同,Windows 载体的 per-task
部分只有**小文件**:builder 从 prepared tree(与虚拟介质共享的 ISO-sha 缓存)
取 bootmgr/bootx64.efi/BCD/boot.sdi/原版 boot.wim,经 wimlib 向 boot.wim 的
Setup 镜像(Boot Index)灌入 `autounattend.xml`(根)与 `mammoth/task.json`
(KB 级)。投递面是 iPXE(wimboot 唯一官方宿主,`kernel wimboot` + 逐文件
`initrd` 带内存名):per-task 树投 `wimboot` + 五个引导文件,iPXE 脚本按 entry
的 wimboot 形态渲染(`internal/netboot/script.go`);grub 侧对 wimboot entry
渲染显式 exit(shim→grubnet 链无 wimboot 路径,干净掉盘)。

**投递路由(builtin + external 同源)**:wimboot 是 bzImage 形态的无签名二进制,
shim→grubnet 链无法把文件递给 chainload 的镜像(grub UEFI 加载器无 wimboot 路径,
wimboot 文档也只认 iPXE)——因此 **wimboot entry 的 UEFI x64 客户端由 proxyDHCP
按 MAC 解析后直发未签名 `ipxe-amd64.efi`**(普通 PXE ROM 的 BIOS 侧本就经
undionly 进 iPXE,零改动);external 逃生门的 kit 增导出 `ipxe-amd64.efi`,
dnsmasq example 附按 MAC 钉 Windows 机器的示例段。

**install 源:部署层 SMB 导出 + startnet(2026-09-20 落地)**:
`install.wim` **不能灌进 boot.wim**——增强后 wim 总量 4.8G 跨 4 GiB 边界,
Server 2019 的 bootmgr ramdisk 路径直接拒载(`0xc0000225 \windows\system32\
boot\winload.efi ... missing or contains errors`);同链路对照:原版 boot.wim
与仅灌小文件的 boot.wim 均 WinPE 正常启动、灌入的 autounattend 被 setup
读取解析。此前评估过的"install.wim 并入 boot.wim = X: 即虚拟 DVD"形态
就此否定;Go 生态亦无成熟的纯 Go SMB server(go-smb2 只有 client)——
**install 源因此交部署层提供**(与 NFS 介质导出完全同哲学,引擎零新增
服务面):部署者把介质仓库导成只读 SMB share(248 上即 samba 一个
share,或 Windows 文件共享),引擎以 `MAMMOTH_WINDOWS_INSTALL_SMB_UNC`
(UNC)+ 可选 `_USER`/`_PASSWORD` 三元消费。渲染面据此生成
**startnet.cmd**(wimlib 覆盖灌入 boot.wim 的 WinPE 启动钩子):
wpeinit → net use Z:(重试环,凭据经字符白名单校验——cmd 无安全引用)
→ `Z:\sources\setup.exe /unattend X:\autounattend.xml`(setup 从自己的
启动位置解析 install.wim,WDS 同款,无需 per-image 参数)。提交门禁
`SCHEMA_WINDOWS_SMB_SHARE_REQUIRED` 拦未配置导出的 windows PXE
(能力位 `capabilities.windows_smb_share` 对外可见)。

**qemu 实证(2026-09-20)**:startnet 驱动的 SMB 链已走通多轮——WinPE 起、
net use 映射 samba guest share、**setup 从共享启动并解析 autounattend**
("Windows 安装程序/安装程序正在启动"屏)。pending:完整受理轮(GPT
落盘)——setup 报"无法分析 <DiskConfiguration> 设置",**NVMe 与 IDE 盘
均复现**,排除盘型枚举;诊断版 startnet(dir/install.wim 存在性输出)已
制备,待接 setup 的 Panther 日志通道(setupact/setuperr 回传——WinPE 侧
curl.exe 可 POST,需在机器面开诊断接收端点)定位解析失败的确切子项。
另记:rig 的"no HTTP pulls"判定恒假——mammoth 不打 GET access log,
改用 dnsmasq tftp 日志或补 access log(待办)。**rig 层两修已固化**(external-win-e2e.sh):①guest 掉 UEFI Shell
且无 DISCOVER 的"偶发"根因=**OVMF vars.fd 的 BootOrder NVRAM 多轮
复用被块设备顶掉网络项**——每轮 fresh vars 修复;②iPXE re-DHCP 偶发
对 OFFER 挑剔循环——dhcp-host 静态 IP + no-ping + --log-dhcp。

**边界(显式)**:
- **Secure Boot 必须关闭**:固件只验 NBP 层,wimboot/iPXE 均无微软链签名;
  站点自行 MOK 纳管 iPXE 属部署层策略,mammoth 不拥有。
- **目标机内存 ≥8G**(WinPE 466M wim + SMB 装机运行时,余量充足;此前
  4.8G wim 形态的内存压力随否定一并消失)。
- **部署层 SMB 导出为前置**(`MAMMOTH_WINDOWS_INSTALL_SMB_UNC`,只读指向
  介质仓库;guest 或固定凭据均可,凭据字符限 `[A-Za-z0-9._@-]`——cmd
  元字符不可安全引用);未配置时 windows PXE 提交即
  `SCHEMA_WINDOWS_SMB_SHARE_REQUIRED`。

**qemu 实验记录(2026-09-20,external rig `scripts/windows-dev/
external-win-e2e.sh`)**:①SB OFF 轮:站点 DHCP(dnsmasq 按 MAC 钉
ipxe-amd64.efi)→ iPXE re-DHCP(opt 175 tag)→ boot.ipxe 蹦床 → per-MAC
wimboot 脚本 → HTTP 拉 wimboot+五件 → **WinPE 完整启动**(原版与小文件
增强版两轮,后者 setup 读到 autounattend);②>4G boot.wim 轮:0xc0000225
(winload.efi),否定"install.wim 并入"形态;③SB ON 轮未跑——SB 下固件
拒未签名 NBP 是架构性边界(与 arm64 AAVMF 无 PXE 栈同类),qemu 补测
优先级低。**环境坑(本机)**:brew wimlib 在 macOS 迁移/升级后签名失效,
进程启动即 UNE 挂死(连 `--version` 都挂),`codesign --force --sign -`
对 bin/lib 重签即愈;Docker Desktop 默认 VM 内存 7.65G 装不下 8G guest
(settings-store.json `MemoryMiB=16384` 后重跑通过)。

### SMB 链全通 + unattend 交互三关修复(2026-09-21,qemu 实证)

**install 源 SMB 链收通**:net use 根因 = WinPE 无凭据 net use 发 NULL
session 被客户端拒——渲染改显式 `guest/空密码`(samba 侧
`map to guest = Bad User` 承接,AllowInsecureGuestAuth 注册表位随行);
setup 从 `Z:\pool-store\<sha>\win\tree\sources\setup.exe` 正常启动。
**ModifyPartition Order 跳号真 bug**:Order 误用物理分区号(MSR 占位致
1,3 跳号),setup 报 0x8007000d 拒整个 DiskConfiguration——修为 Order 用
ModifyPartitions 连续计数、PartitionID 保持物理号。

**unattend 交互三关(语言页 → 密钥页 → 磁盘配置),全部 qemu 实证**:

1. **语言选择页(根因 = 组件名错)**:windowsPE pass 渲染的组件名
   `Microsoft-Windows-International-WinPE` 不存在(正确名
   **`Microsoft-Windows-International-Core-WinPE`**)。错误名在 XML 层
   完全合法(setup 正常解析),但 SMI 校验整体拒绝——setupact 实证
   "找不到与给定的命名空间匹配的组件",Setup language 与 Target
   language 均未进 blackboard,IBS 落
   `Could not determine Target language. Will ask to show UI` 弹语言页。
   **三种语言值形态(en-US 指定/无指定/zh-CN)均复现的谜底即此:组件名
   错,填什么都不生效**。UI 层的 "Failed to load en-US resources"
   (zh-CN 单语言介质无 en-US mui,fallback 内置资源)是伴生噪音,不是
   弹页原因。修复 = 组件名纠正 + 语言值对齐介质语言(驱动 mediaLocale
   声明,当前 zh-CN + `0804:00000804`;en 介质变体注册时扩展)。
2. **产品密钥页(KMS key 形态被否定)**:unattend 带 Key(哪怕微软公开
   文档的 Server 2019 Standard KMS client setup key)会让 setup 走
   key-validation 路径,网络启动形态下校验失败(0xC004F050,setupact:
   `ProductKey Value=NULLSTR → SkuGetImageProductKeyFiles → alternate
   key 检索失败 → ShowUI=1`),弹"激活 Windows"页无人可点。正解 =
   **Key 空段 + `sources\ei.cfg`**([Channel] Volume,builder
   writeWindowsScripts 落池树,injector v1→v2 强制存量树重建):空 Key
   时 setup 转而找 ei.cfg/pid.txt 定通道,retail 介质无 pid.txt,缺
   ei.cfg 即 0x80070002 报错弹页——两者配套后密钥页跳过。
3. **磁盘配置页**:ModifyPartition Order 跳号(见上)修复后
   DiskConfiguration 零交互受理。

**验收(2026-09-21,external rig `--full`)**:guest booting 后 **2 分钟
GPT 落盘**(`EFI PART` @ LBA1)——语言页、密钥页、DiskConfiguration 全
部零交互通过,setup 进入镜像应用(两次复现)。六阶段尾段(`--nostop`:
SetupComplete 回调 → 任务收敛)在 TCG 长跑下不稳定——前四阶段绿后
install_os 复制段 qemu 无声退出(无内核 OOM、stderr 干净;8G 的 OOM×2
已由 4G guest 解决,4G 死因不明)——环境边界非产品问题,六阶段决断留
真机窗口。**诊断回传腿修复**:
startnet 的 `curl -T`(PUT)撞机器面 POST-only 端点 → 405 → `-sf`
静默失败,腿从未通过——修 `-X POST --data-binary`;SMB copy 腿保留
(read-only 导出下不触发,语义即"导出可写才走")。

### 真机轮闭环(2026-09-21,2288H,iBMC 6.41)

**七轮迭代,六阶段全绿**:verify_layout→configure_raid→prepare_media→boot→
install_os→verify_ready 全部 succeeded,系统起 LogonUI(Server Core),
静态网按 spec 落网(LOM1 = .215/24,gw .1,SetupComplete 按 MAC 绑定
LOM1 ✓)。真机暴露并修复的三层问题:

1. **env UNC 转义链**:部署侧 env 文件写 UNC 时被 shell 多层转义成四重
   反斜杠(`\\\\host\\share`),dotenv 不做转义、原样进渲染 → net use
   错误 67(找不到网络名)。教训:反斜杠类的 Windows 值经 ssh/env/dotenv
   链路时用 base64 或单引号 heredoc 传递,每层验证 repr。
2. **samba 服务端 guest/tree-connect 拒绝**:248 的 smb.conf [global] 存在
   历史遗留 `valid users = root`(且 95/96 两行同名参数后值覆盖前值)——
   WinPE 的 net use 先 TreeConnect `\\host\IPC$`(SMB 协议固定前置),
   继承 global 名单被拒 → 错误 5(拒绝访问);share 段自己的 valid users
   修好也没用。修复:global 名单补 nobody/guest/专用账号。**smbclient 直连
   share 绕过 IPC$,所以本机测试一直假绿——抓包(tshark 解析 TreeConnect
   路径与 NT Status)才定位**。专用账号 `mammoth-smb`(smbpasswd,share
   只读)替代 guest 形态,顺带绕开客户端 insecure-guest 策略面。
3. **SetupComplete 回调链断裂(task.json 可达性假设泄漏)**:task.json 只
   烘在 boot.wim(X: ramdisk),WinPE 阶段可达;setup 应用镜像后自动重启,
   X: 消失,SetupComplete 的 ps1 找不到配置 → 静默跳过静态网与完成回调
   → 任务 install_os 永等(qemu 六阶段尾段从未跑完,此盲区真机第一跑
   暴露)。修复:ps1 改为 $PSScriptRoot\task.json 优先(injector v3),
   startnet 诊断循环轮询把 task.json 拷进已应用镜像的
   Windows\Setup\Scripts(setup 自动重启前 KB 级拷贝,幂等)。

**遗留点**:①SetupComplete 的自动执行本轮未生效(手动跑 ps1 才收敛;
Windows 是否触发/执行失败待查 C:\Windows\Panther\setupact.log),下轮
复核;③机器入站 ICMP/RDP
默认被 Windows 防火墙拦(ping 不通属预期,非缺陷)。

### 真机轮:完成触发链定位与修复(2026-09-21 下午~晚,第八~十轮)

SetupComplete 自动执行未触发(根因未完全坐实,setupact 零记录)后,
完成触发链经三轮真机收敛:

1. **RunSynchronous 尝试失败**:Shell-Setup(oobeSystem)没有该元素
   (它属于 Microsoft-Windows-Deployment/Setup 组件),setup 中止 pass
   并弹"组件或设置不存在"——schema 校验精确。
2. **子元素顺序违规**:Shell-Setup 内插入 AutoLogon/FirstLogonCommands
   在 OOBE 之后 → 整份 unattend 在**最早的 offlineServicing pass** 报
   "无法应用无人参与设置"并取消安装——组件内子元素必须按 schema 字母序
   (AutoLogon → FirstLogonCommands → OOBE → UserAccounts)。
3. **FirstLogonCommands + AutoLogon(LogonCount=1)落地生效**:自动登录
   Administrator → 首登命令执行 ps1(配静态网 + POST 完成回调)→ 回调
   **全自动到达**,六阶段绿;ps1 尾部清 Winlogon 的
   DefaultPassword/AutoAdminLogon 明文残留。SetupComplete 保留为后备
   路径(ps1 幂等)。

**verify 语义(windows)**:完成回调即验证面(回调前置条件 = 静态网已
配成功);带内 SSH 不默认开启(改变系统安全面,属部署方策略,可做成
spec 显式声明)。机器入站 ICMP/RDP 默认被 Windows 防火墙拦(ping 不通
属预期)。

**rig 层三修(external-win-e2e.sh 固化)**:①guest 网卡必须 **e1000**
(介质 boot.wim 无 virtio 驱动,virtio 网卡下 WinPE 无链路,net use 永远
起不来——与 9/19 探针 rig 同约束);②guest 内存 **4G**——8G guest 被
Docker VM 全局 OOM 杀(两轮同型:dmesg `Out of memory: Killed process
qemu-system-x86`,RSS ~9G;装机期 install.wim 走 SMB 不进内存,4G 富余
且 TCG 更快);③容器 apk add 重试 5 次 + 工具存在性硬校验(网络抖动
静默缺包会让 dnsmasq/samba/qemu 全空转)。附带勘误:增强 boot.wim 是
**~450M**(原版 + 小文件),此前注释里的 "4.7G" 是被否定的灌
install.wim 形态的记忆残留。

### agent apply-image 落地(2026-09-22,终局通路兑现,qemu 实证前置)

**通路定策兑现(两段式,方案 A)**:机器引导 **alpine agent**(Linux 装机
同款载体)在机器侧 `wimlib apply` 把预备树 install.wim **直接铺到未挂载的
NTFS 卷**(wimlib 内建 libntfs-3g 直写,无需挂载),并 in-wim 注入首启配置
(unattend(仅 specialize+oobeSystem,无 windowsPE pass)落 `\Windows\Panther`
+ task.json 落 Setup\Scripts + SpBcd 剥离版 Specialize.xml);**ESP 留空**,
编排侧在 applied 回报后**重挂 wimboot 载体**(startnet 换 bcdboot 形态)
二次引导 WinPE,由 **bcdboot 原生生成 BCD**——这正是 setup.exe 自己的时序,
也是唯一能让 NT 的 BcdOpenStore 接受的 store 来源。重启后
specialize/oobeSystem→FirstLogon→mammoth-complete.ps1 回调链与 setup 路径
**逐字节一致**,verify_ready 零改动。

**为何放弃手工 BCD(真机定案,2026-09-22)**:首版通路的"介质模板 BCD
预烤"(`bcdpatch.py` 就地改写 setup loader 条目 {7619dcc9} 的 device blob)
在 2288H 真机 apply 全通后,**first boot 的 specialize 阶段弹"无法更新
计算机的启动配置"**——NT 的 BCD 层无法读/写模板派生的手工补丁 store
(bootmgr 与 hivex 均可读,NT 打开 store 报 0xC0000098;SpBcd 剥离、NVRAM
条目、脏位、校验和方向均已逐一实验排除)。外部评审(含 PZ regf 详解 +
ReactOS cmlib 源码核对)定案:NT 校验项远多于 bootmgr,手工 hive 对
BcdOpenStore 永远不合法,**唯一贴近微软原生的修复 = 让 bcdboot 生成**。
两段式时序与 setup.exe 完全同构(WinPE 里 bcdboot 生成 BCD 后才重启进
specialize)。

**两段式编排(同一任务,两次引导)**:①agent 段 = 分区(GPT: ESP 300M +
MSR 16M + NTFS rest)→ mkntfs → HTTP 拉 install.wim → in-wim 注入 →
POST `applied` → 重启;②bcdboot 段 = 编排侧收到 applied 后**先断电**(机器
正在自行重启,registry 行即将被翻转为 wimboot 形态,不按住会撞进半翻转
状态)→ 同 token 重建 boot tree(BuildWindowsWimboot,bcdboot startnet
烧入 boot.wim,unattend/task seed 可选缺省)→ netboot 行翻转 wimboot →
`SetBootDevice(PXE, once)` + 上电;WinPE startnet:diskpart 给 ESP 派 S: →
探 NTFS 卷盘符 → `bcdboot W:\Windows /s S: /f UEFI` → **验收门禁
`bcdedit /store S:\EFI\Microsoft\Boot\BCD /enum all`** → curl POST 裁定
标记到 diag 通道 → **原地等待**(绝不自启重启——引擎要先释放 PXE 行再
power cycle,自启会赛跑重进 WinPE);编排侧见标记即释放 PXE + power cycle,
直落盘进 first boot。state machine(`bcdboot_armed_at`/`bcdboot_done_at`)
持久化在 task context,stage 重入零重复。

**PXE 传送面(两段共链)**:wimboot 载体走 plain iPXE(wimboot 无 shim/grub
路径),agent 载体的条目用 iPXE 语法渲染同样可走 plain iPXE——external
dnsmasq 模式下把机器 MAC **全程钉 `ipxe-amd64.efi`**(kit conf 的 winboot
pin),两段共用一条静态链,**无需中途换钉**;builtin proxyDHCP 模式则按
entry kind 自动切换(shim→agent,ipxe→wimboot),零配置。

**Spike 实证(qemu,2026-09-21/22)**:①工具链:alpine extended ISO 无
wimlib/ntfs-3g → fetch-and-pin 同源 apk 闭包 6 文件(wimlib+libwim+
libntfs-3g+libfuse3+mkntfs+libuuid,~0.9M)纯净环境跑通,直写未挂载 NTFS
apply 成功(boot.wim img1,23470 文件);②启动闭环:apply 镜像 →
bootmgfw→winload→WinPE→startnet 全链路截图证据。(②的 BCD 格式考证
(device blob 88 字节等)随手工补丁路线一并退役,git 历史可考。)

**集成面**:`boot.installer: setup|agent`(windows 专用,其他发行版提交即拒
`SCHEMA_INVALID_BOOT_INSTALLER`;agent 免 SMB 门禁);windows 驱动
`NetbootCarrierFor` 按输入选载体(agent → alpine_netboot);答案集 = 共享
行格式的 agent-plan.sh/json + unattend-panther.xml + task.json +
win-specialize.xml(经 /render/<token> 下机)+ bcdboot startnet/winpeshl
(seed 名 `mammoth/startnet.cmd`/`mammoth/winpeshl.ini`,**机器侧从不按名
拉取**——编排侧在 applied 后整体作为 seed 传入 BuildWindowsWimboot 烧入
boot.wim);runtime windows-apply 分支(顺序: RAM 预检→GPT 落盘→mkntfs→
直写 apply→in-wim 注入→POST applied→重启);install.wim 经
`/netboot/store/<sha>/win/tree/` HTTP 投递;新配置
`MAMMOTH_WINDOWS_APPLY_ALPINE_ISO`(extended ISO:机器侧包池需
sfdisk/partx/dosfstools);wimlib/mkntfs 闭包为 pinned 资产
(`assets/win-apply/` + `scripts/fetch-win-apply-tools.sh`)。
e2e:`external-win-e2e.sh`(wimboot rig;--full 等六阶段)。
**真机窗口(2026-09-22,2288H,多轮)**:**apply 链路真机全通**——载体
引导/HTTP 拉 wim(4195MiB)/wimlib 直写 RAID 卷/in-wim 注入/重启全部打通;
窗口内修五缺陷(EnsureISO 裸路径回退、gen BootSpec 丢 installer、plan 丢
size_bytes、task.json 两段名 401、ntfs3 挂死→in-wim 注入)+ 完成回报
两相化(agent=applied,Windows first boot=ok 才终态,修复假绿)。手工
BCD 路线的 specialize 卡点由两段式(方案 A)接棒。
**方案 A 真机闭环(2026-09-22,job_57ef0347654e,六阶段全绿)**:agent 段
(12:18-12:24)→ applied → 二段引导(断电→wimboot bcdboot 树→PXE once,
12:28)→ bcdboot 段(plain iPXE→WinPE→**BCDBOOT OK:bcdboot 生成 +
bcdedit 枚举成功,NT BcdOpenStore 门禁通过——0xC0000098 死点终结**,
12:32)→ 释放 PXE+cycle → first boot(specialize 无错误框)→ 12:39 回调
"windows setup finished" ok → verify_ready ✓,全程 ~28 分钟;静态网
.215 按 spec 落网(ARP 证实)。已知行为:完成回调源 IP 为站点 DHCP 租约
(.218)而非声明静态(Windows 默认路由竞争),spec 落网判定看 ARP;WinPE
内 curl 由 builder 从 install.wim 补种(介质 boot.wim 不带 curl)。诊断面
固化:VGA 冻结(console 切 ttyS0)属预期,agent 步骤级 diag 回传 +
bcdboot 段裁定标记为排障主通道。
**自动通路判断(boot.installer=auto,2026-09-22 落地)**:提交时声明
auto → prepare 阶段按部署事实判定——SMB 导出
(MAMMOTH_WINDOWS_INSTALL_SMB_UNC)已配置走 setup 主线(驱动覆盖完整),
未配置走 agent apply(无 SMB 依赖);硬件驱动覆盖检测(机型↔inbox
驱动映射)留作后续增强。提交门对 auto 免 SMB 门禁(判定在 prepare 落地)。
**遗留**:~~cancel 不释放 netboot 条目~~(已修 2026-09-23:终态释放先重读
DB 任务记录——claim 快照没有 prepare patch 的 token/strategy,陈旧解析误
路由 virtual-media 全漏;PG 回归钉住);~~机器状态机装完停留 discovering~~
(已修 2026-09-23:ramdisk 探针成功与 verify_ready 成功两处回置 ready,
根因是探针开转换不收口);ntfs3 目录态 apply;SB ON(需内核签名);装完会话
文字渲染(见 runbook 开放问题)。
