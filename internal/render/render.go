// Package render is the answer-file rendering layer (docs/06-install-pipeline.md §2.2, §5):
// rendering is a pure function render(spec, machine) → answer files. No
// external calls (no snapshot lookups, no BMC) — testable and deterministic.
// Templates are organized by distro dialect, contributed by distro drivers;
// adding a distro means adding a driver implementation plus templates with
// zero orchestration changes.
package render

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/3th1nk/mammoth/internal/bmc"
)

// Arch is an installation architecture.
type Arch string

const (
	ArchAMD64 Arch = "amd64"
	ArchARM64 Arch = "arm64"
)

// SupportLevel declares how completely a driver supports keep-partition
// semantics; it feeds the distro support matrix and submit-time validation
// (docs/06-install-pipeline.md §5).
type SupportLevel string

const (
	SupportFull    SupportLevel = "full"
	SupportPartial SupportLevel = "partial"
	SupportNone    SupportLevel = "none"
)

// AnswerFile is one rendered file delivered via the task-token URL.
type AnswerFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// BootParams are the installer kernel arguments baked into the boot media.
type BootParams struct {
	KernelArgs string `json:"kernel_args"` // inst.ks=… inst.repo=…
	AnswerURL  string `json:"answer_url"`
	// InstallerAutoReboot declares that the installer reboots by itself when
	// it finishes (anaconda's reboot, subiquity's shutdown:reboot). d-i
	// stalls on its "Installation complete — remove the media" confirmation
	// dialog instead; for those installers the pipeline issues the reboot
	// itself after the deferred media release.
	InstallerAutoReboot bool `json:"installer_auto_reboot,omitempty"`
	// NetbootKernelArgs overrides KernelArgs when the task boots via PXE —
	// the network-install source (preseed/url, casper nfsroot) is shaped
	// differently from the offline CD mount. Empty means the ISO args apply
	// verbatim (the RHEL case: inst.repo=nfs: serves both carriers).
	NetbootKernelArgs string `json:"netboot_kernel_args,omitempty"`
}

// WithExtraArgs appends the user-declared installer kernel arguments to a
// composed boot line (boot.kernel_args, docs/04-install-spec.md §5.4). The
// tokens were validated at parse (single whitespace-separated words,
// conservative charset — no quoting, no `;`), so plain concatenation is safe
// in both interpolation contexts the args reach: iPXE `kernel` lines verbatim
// and GRUB `linux` lines (via the renderer's ; escaping).
func WithExtraArgs(args, extra string) string {
	if extra == "" {
		return args
	}
	return strings.TrimSpace(args) + " " + extra
}

// NetbootInputs carries the PXE-install source locations (non-nil when the
// submission pinned boot.strategy=pxe, docs/06-install-pipeline.md §3.3):
// drivers with a network-install source shape their args / seed against it.
type NetbootInputs struct {
	// PoolURL is the HTTP install-source pool: the distro ISO's shared,
	// content-addressed unpack (<ExternalURL>/netboot/store/<sha256>/iso).
	PoolURL string
	// NFSRootURL is the NFS install-source tree in casper's nfsroot form
	// (host:/path — MediaBaseURI + the shared pool-store path).
	NFSRootURL string
	// AptMirror is the apt mirror the installer env should use for package
	// fetches (deployment-configured; empty = the distro default). Rendered
	// into the seed's apt module — without it, subiquity checks the distro
	// default mirror, which offline/mirrorless install L2s fail and gate
	// the install behind a dialog (real-hardware, 2288H).
	AptMirror string
	// InstallSMBUNC/User/Password feed the windows wimboot carrier's
	// startnet: WinPE maps this deployment-provided SMB export and runs
	// setup from it (the SMB analog of the NFS media export — docs/compat/
	// distros.md §windows). Empty UNC = no export configured; the submission
	// gate rejects windows PXE before anything renders.
	InstallSMBUNC      string
	InstallSMBUser     string
	InstallSMBPassword string
	// InstallSMBImagePath is the share-relative directory holding the
	// prepared windows tree (pool-store/<sha256>/win/tree) — setup.exe and
	// install.wim live under its sources/ below.
	InstallSMBImagePath string
	// InstallWimURL/Index feed the windows agent apply-image path
	// (boot.installer=agent): the agent pulls install.wim over HTTP from the
	// prepared win tree (no SMB export involved) and wimlib-applies the
	// server-resolved image index onto the declarative NTFS volume. Index 0
	// = unresolved (render rejects; the index lookup is server-side).
	InstallWimURL   string
	InstallWimIndex int
	// PoolPublicKey is the binary OpenPGP keyring of the pool signing key —
	// the HTTP pool is a signed offline mirror, and the installer's apt needs
	// this key in its trustdb to pass apt-setup's mirror verification. Nil
	// when no pool key is configured (unsigned pool: apt setup will fail).
	PoolPublicKey []byte
	// StaticIP/StaticRouter/StaticMask describe the DHCP-pool reservation
	// made for this machine at arm time (DHCP-carrier installs, ubuntu PXE):
	// the installer gets them as a static ip= kernel argument because the
	// casper initramfs's boot-time DHCP proved racy on real hardware (udev
	// renames the NIC mid-ipconfig), and the reserved address is sticky —
	// the installed system renews the same lease. Empty on deployments
	// without the DHCP pool (drivers fall back to their DHCP-only shape).
	StaticIP     string
	StaticRouter string
	StaticMask   string
}

// NetbootCarrier declares where a distro's PXE boot files come from.
type NetbootCarrier string

const (
	// NetbootCarrierISO — the boot files extract from the distro ISO itself
	// (RHEL pxeboot, casper).
	NetbootCarrierISO NetbootCarrier = "iso"
	// NetbootCarrierDINetboot — the ISO's d-i initrd is the cdrom flavour,
	// useless over the wire; the boot files come from the distro's official
	// netboot tarball instead (a deployment-configured carrier,
	// MAMMOTH_PXE_DI_NETBOOT).
	NetbootCarrierDINetboot NetbootCarrier = "di_netboot"
	// NetbootCarrierAlpineNetboot — the agent installer's carrier: the alpine
	// NETBOOT tarball (MAMMOTH_PROBE_ALPINE_NETBOOT, shared with the ramdisk
	// probe) supplies kernel/initrd/modloop, and the distro ISO contributes
	// its /apks package repository. The agent's apkovl overlay rides the
	// boot tree and is fetched by URL (apkovl=).
	NetbootCarrierAlpineNetboot NetbootCarrier = "alpine_netboot"
	// NetbootCarrierWimboot — the Windows carrier: wimboot assembles the
	// WinPE memory environment from the media's own boot files, and the
	// augmented boot.wim carries the answer file AND the install source, so
	// there is no unpacked pool tree at all (NetbootPoolNone). Delivered by
	// iPXE — the only documented wimboot host (docs: ipxe.org/wimboot).
	NetbootCarrierWimboot NetbootCarrier = "wimboot"
)

// NetbootPool declares how a distro's PXE install source is served.
type NetbootPool string

const (
	// NetbootPoolNone — no unpacked source tree needed (RHEL: anaconda
	// mounts the NFS-hosted ISO directly via inst.repo).
	NetbootPoolNone NetbootPool = ""
	// NetbootPoolHTTP — the ISO unpacks under the boot tree and serves as a
	// plain HTTP pool (d-i's mirror: dists/ + pool/, offline semantics kept).
	NetbootPoolHTTP NetbootPool = "http_pool"
	// NetbootPoolNFS — the ISO unpacks under the boot tree and is consumed
	// over NFS (casper's netboot=nfs squashfs root).
	NetbootPoolNFS NetbootPool = "nfs_tree"
	// NetbootPoolPlain — the ISO unpacks under the boot tree and serves as a
	// plain tokenless tree (no d-i pool semantics): RHEL-lineage kickstart
	// installs point inst.repo straight at the tree root and anaconda
	// consumes repodata/ + Packages/ from it (an HTTP ISO file is not
	// installable — anaconda fetches only unpacked trees over HTTP).
	NetbootPoolPlain NetbootPool = "plain_tree"
)

// NetbootInstallDriver is the optional capability describing how a distro
// boots and sources its installer over PXE (docs/06-install-pipeline.md
// §3.3). Drivers that do not implement it get the RHEL treatment: boot
// files from the ISO, no unpacked source tree.
type NetbootInstallDriver interface {
	NetbootCarrier() NetbootCarrier
	NetbootPool() NetbootPool
}

// NetbootInstallOf reports a driver's PXE carrier and install-source pool.
func NetbootInstallOf(d OSDriver) (NetbootCarrier, NetbootPool) {
	if n, ok := d.(NetbootInstallDriver); ok {
		return n.NetbootCarrier(), n.NetbootPool()
	}
	return NetbootCarrierISO, NetbootPoolNone
}

// DynamicNetbootCarrier is the optional capability for drivers whose PXE
// carrier depends on the resolved install inputs — the windows driver boots
// the wimboot carrier for the setup.exe path (boot.installer=setup, the
// default) and the alpine netboot carrier for the agent apply-image path
// (boot.installer=agent). The static NetbootInstallDriver value stays the
// default for inputs that carry no explicit installer.
type DynamicNetbootCarrier interface {
	NetbootCarrierFor(in InstallInputs) NetbootCarrier
}

// NetbootInstallOfInputs resolves the effective carrier for a render: the
// dynamic capability (installer-aware) wins over the static declaration.
func NetbootInstallOfInputs(d OSDriver, in InstallInputs) NetbootCarrier {
	if dc, ok := d.(DynamicNetbootCarrier); ok {
		return dc.NetbootCarrierFor(in)
	}
	carrier, _ := NetbootInstallOf(d)
	return carrier
}

// AgentInstaller is the optional capability marking drivers whose install
// runtime is the mammoth agent initramfs (docs/12-agent-initramfs.md) — a
// distro installer never runs on the machine; the agent partitions the disks
// and installs the base system from the pool itself. The boot carrier must
// add the agent's apkovl overlay (built by the builder) to the boot media in
// addition to the rendered answer files.
type AgentInstaller interface {
	AgentInstaller() bool
}

// IsAgentInstaller reports whether the driver runs the agent install runtime.
func IsAgentInstaller(d OSDriver) bool {
	a, ok := d.(AgentInstaller)
	return ok && a.AgentInstaller()
}

// HTTPTreeSource reports whether the install source is an http(s) TREE url
// (no .iso suffix) — an anaconda-installable shape on its own (boot.iso media
// with network packages), so the kickstart driver keeps the url command and
// prepare must not stage it as an ISO (staging would download the directory
// index and fail the unpack). The suffix check strips a query/fragment first:
// a .iso url carrying a token parameter is still an ISO file, not a tree.
// ISO files, engine-local cache paths, nfs:// and bare paths are not tree urls.
func HTTPTreeSource(source string) bool {
	if i := strings.IndexAny(source, "?#"); i >= 0 {
		source = source[:i]
	}
	return (strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")) &&
		!strings.HasSuffix(source, ".iso")
}

// ── resolved inputs (produced by verify_layout / orchestration) ─────────────

// ResolvedDisk is a selector-resolved install target.
type ResolvedDisk struct {
	Device string `json:"device"` // kernel name, e.g. nvme0n1
	Serial string `json:"serial,omitempty"`
	// SizeBytes carries the inventory-reported capacity — %pre uses it to
	// re-identify the device when Device is not a kernel name (Redfish
	// logical drive names differ from installer device names).
	SizeBytes int64 `json:"size_bytes,omitempty"`
	Wipe      bool  `json:"wipe"`
	KeepDisk  bool  `json:"keep_disk,omitempty"` // keep: disk — untouched
	// KeepParts (keep: partitions): existing partitions to remove (all
	// snapshot partitions not preserved); freed space hosts new partitions.
	Remove []string `json:"remove,omitempty"`
	// Baseline carries the bound snapshot facts for the %pre drift guard.
	Baseline   []BaselinePartition `json:"baseline,omitempty"`
	Partitions []ResolvedPartition `json:"partitions,omitempty"`
}

// BaselinePartition is one snapshot partition bound at verify_layout; the
// %pre guard compares the live table against exactly these numbers
// (docs/06-install-pipeline.md §4).
type BaselinePartition struct {
	Device     string `json:"device"` // full name, e.g. sda1
	Number     int    `json:"number"`
	StartBytes int64  `json:"start_bytes"`
	EndBytes   int64  `json:"end_bytes"`
	SizeBytes  int64  `json:"size_bytes"`
	UUID       string `json:"uuid,omitempty"`
	FSType     string `json:"fstype,omitempty"`
	Mountpoint string `json:"mountpoint,omitempty"`
}

// ResolvedPartition is one declared partition on a resolved disk.
type ResolvedPartition struct {
	Mount  string   `json:"mount"`
	FS     string   `json:"fs"`
	SizeMB int      `json:"size_mb,omitempty"` // 0 + Grow for "rest"
	Grow   bool     `json:"grow"`
	Flags  []string `json:"flags,omitempty"` // e.g. esp
	// Preserve: reuse the existing partition unformatted, mounted by its
	// original UUID (docs/04-install-spec.md §5.1).
	Preserve bool   `json:"preserve,omitempty"`
	Number   int    `json:"number,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	OnPart   string `json:"on_part,omitempty"` // full kernel name, e.g. sda1
}

// SyslogHost derives the installer remote-syslog target from the answer
// base URL — bare hostname, no port (preseed netbootKernelArgs precedent:
// an IP literal is the common shape and needs no resolver). Empty when the
// base URL is absent or hostless: callers omit the syslog argument rather
// than render a broken one.
func SyslogHost(answerBaseURL string) string {
	if answerBaseURL == "" {
		return ""
	}
	u, err := url.Parse(answerBaseURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// SyslogTarget renders the syslog argument value for one host: host:port
// when the sink moved off 514 (UDP 514 is contested on multi-tenant hosts —
// an ops collector grabs it first and the installer's logs silently feed
// the wrong daemon, 2026-10-29), bare host on the default. busybox
// syslogd -R (casper), anaconda inst.syslog and d-i all accept host:port.
func SyslogTarget(host string, port int) string {
	if port == 0 || port == 514 {
		return host
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// NormalizeESP auto-applies the esp flag to /boot/efi partitions that do
// not carry it. Curtin (autoinstall) and the agent runtime require the flag
// to type the partition as an EFI System Partition — unlike anaconda, which
// infers it from the /boot/efi mountpoint (real-hardware 2288H: a bare
// /boot/efi rendered a plain fat32 partition and subiquity rejected the
// whole storage config with "did not create needed bootloader partition").
// Mutates the slice elements in place; callers own the input view.
func NormalizeESP(disks []ResolvedDisk) {
	for i := range disks {
		for j, p := range disks[i].Partitions {
			if p.Mount == "/boot/efi" && !hasEspFlag(p.Flags) {
				disks[i].Partitions[j].Flags = append(append([]string(nil), p.Flags...), "esp")
			}
		}
	}
}

func hasEspFlag(flags []string) bool {
	for _, f := range flags {
		if f == "esp" {
			return true
		}
	}
	return false
}

// NetworkEntry is one network declaration (docs/04-install-spec.md §5.2).
type NetworkEntry struct {
	Match   *NetMatch `json:"match,omitempty"`
	SetName string    `json:"set_name,omitempty"`
	Bond    *NetBond  `json:"bond,omitempty"`
	VLAN    *NetVLAN  `json:"vlan,omitempty"`

	Addresses   []string   `json:"addresses,omitempty"` // CIDR
	Routes      []NetRoute `json:"routes,omitempty"`
	Nameservers []string   `json:"nameservers,omitempty"`
	Search      []string   `json:"search,omitempty"`
	MTU         int        `json:"mtu,omitempty"`
}

type NetMatch struct {
	MAC        string `json:"mac,omitempty"`
	PCIAddress string `json:"pci_address,omitempty"`
	Name       string `json:"name,omitempty"`
}

type NetBond struct {
	// Slaves reference interfaces by MAC — resolved to names at install time.
	SlavesMACs []string          `json:"slaves_macs,omitempty"`
	Mode       string            `json:"mode,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
}

// bondModes maps every accepted spec spelling of a bonding mode to its
// kernel name — the canonical name plus the numeric alias. The kernel name
// is what both output paths take verbatim (anaconda --bondopts, curtin bond
// parameters).
var bondModes = map[string]string{
	"0": "balance-rr", "balance-rr": "balance-rr",
	"1": "active-backup", "active-backup": "active-backup",
	"2": "balance-xor", "balance-xor": "balance-xor",
	"3": "broadcast", "broadcast": "broadcast",
	"4": "802.3ad", "802.3ad": "802.3ad",
	"5": "balance-tlb", "balance-tlb": "balance-tlb",
	"6": "balance-alb", "balance-alb": "balance-alb",
}

const bondModeList = "balance-rr(0), active-backup(1), balance-xor(2), broadcast(3), 802.3ad(4), balance-tlb(5), balance-alb(6)"

// bondParamAliases folds the cloud-init network-config v2 / netplan spellings
// (and the kernel's own synonyms) onto the canonical kernel parameter names —
// the one vocabulary the spec contract speaks internally. The netplan names
// mirror netplan's parse.c bond table; num_unsol_na is a documented kernel
// alias of num_grat_arp.
var bondParamAliases = map[string]string{
	"mii-monitor-interval":    "miimon",
	"lacp-rate":               "lacp_rate",
	"transmit-hash-policy":    "xmit_hash_policy",
	"fail-over-mac-policy":    "fail_over_mac",
	"primary-reselect-policy": "primary_reselect",
	"arp-interval":            "arp_interval",
	"arp-ip-targets":          "arp_ip_target",
	"arp-validate":            "arp_validate",
	"arp-all-targets":         "arp_all_targets",
	"up-delay":                "up",
	"down-delay":              "down",
	"ad-select":               "ad_select",
	"all-slaves-active":       "all_slaves_active",
	"all-members-active":      "all_slaves_active",
	"min-links":               "min_links",
	"gratuitous-arp":          "num_grat_arp",
	"gratuitious-arp":         "num_grat_arp",
	"packets-per-slave":       "packets_per_slave",
	"packets-per-member":      "packets_per_slave",
	"learn-packet-interval":   "learn_pkt_interval",
	"resend-igmp":             "resend_igmp",
	"num_unsol_na":            "num_grat_arp",
}

// bondParamNames is the accepted canonical set (post-fold). Kernel-only
// names netplan lacks (use_carrier, ad_actor_*, tlb_dynamic_lb) are valid
// spec vocabulary — the ubuntu dialect rejects them at ITS render when it
// cannot express them (docs/04-install-spec.md §5.3 discipline).
var bondParamNames = []string{
	"ad_actor_sys_prio", "ad_actor_system", "ad_select", "ad_user_port_key",
	"all_slaves_active", "arp_all_targets", "arp_interval", "arp_ip_target",
	"arp_validate", "down", "fail_over_mac", "lacp_rate", "learn_pkt_interval",
	"miimon", "min_links", "num_grat_arp", "packets_per_slave", "primary",
	"primary_reselect", "resend_igmp", "tlb_dynamic_lb", "up", "use_carrier",
	"xmit_hash_policy",
}

// Normalized returns a validated copy of the bond declaration: the mode
// folded to its kernel name (numeric aliases accepted, unknown values
// rejected), the params folded onto canonical kernel names (netplan v2
// spellings accepted; the same key declared twice under two spellings
// rejected; unknown keys rejected — a typo'd param is silently inert
// downstream, the exact failure class this validation exists to catch)
// and the link-monitoring default applied. Renderers call it before
// emitting stanzas — a rejected declaration fails the render
// (RENDER_FAILED), far from the machine.
//
// params without miimon get the default 100 — the same value and the same
// arp_interval carve-out the kernel itself applies since v4.18 (commit
// c1f897ce186a). Rendering it explicitly keeps the emitted config
// independent of the runtime kernel's era: pre-4.18 kernels default to 0,
// where the bond comes up and failover silently never happens. A declared
// arp_interval is its own monitoring and mutually exclusive with miimon
// (the kernel disables one when the other is set), so the default stays
// out there.
func (b *NetBond) Normalized() (NetBond, error) {
	out := NetBond{SlavesMACs: b.SlavesMACs, Mode: strings.ToLower(strings.TrimSpace(b.Mode)), Params: map[string]string{}}
	if out.Mode == "" {
		return out, fmt.Errorf("bond mode required; accepted: %s", bondModeList)
	}
	name, ok := bondModes[out.Mode]
	if !ok {
		return out, fmt.Errorf("bond mode %q unknown; accepted: %s", b.Mode, bondModeList)
	}
	out.Mode = name
	if len(out.SlavesMACs) == 0 {
		return out, fmt.Errorf("bond declares no slave interfaces")
	}
	for _, m := range out.SlavesMACs {
		if strings.TrimSpace(m) == "" {
			return out, fmt.Errorf("bond slaves must be selected by mac (an interface selector resolved to no mac)")
		}
	}
	canonical := map[string]string{} // folded name → the raw key that brought it
	for k, v := range b.Params {
		raw := strings.ToLower(strings.TrimSpace(k))
		k = raw
		if alt, ok := bondParamAliases[k]; ok {
			k = alt
		}
		if !slices.Contains(bondParamNames, k) {
			return out, fmt.Errorf("bond param %q unknown; accepted: %s", k, strings.Join(bondParamNames, ", "))
		}
		if prev, dup := canonical[k]; dup {
			return out, fmt.Errorf("bond param declared twice (%s and %s)", prev, raw)
		}
		canonical[k] = raw
		out.Params[k] = strings.ReplaceAll(v, ",", " ")
	}
	if out.Params["miimon"] == "" && out.Params["arp_interval"] == "" {
		out.Params["miimon"] = "100"
	}
	return out, nil
}

// BondName is the interface name of the seq'th declared bond (bond0,
// bond1, …) — the single source of the naming convention that
// vlan.link references.
func BondName(seq int) string { return fmt.Sprintf("bond%d", seq) }

// BondExpected is the post-install verification contract for one declared
// bond: snapshotted into the task context at render time and cross-checked
// against the live system in verify_ready (docs/06-install-pipeline.md §4)
// — a bond that came up with the wrong members (MAC typo, half the pairs
// down, switch-side aggregation missing) installs "green" and dies in
// production; this is what catches it.
type BondExpected struct {
	Name      string   `json:"name"`            // bond0, bond1 … (declaration order)
	SlaveMACs []string `json:"slave_macs"`      // sorted, lowercase
	Mode      string   `json:"mode"`            // kernel name
	MIImon    int      `json:"miimon"`          // expected sysfs miimon; 0 = ARP monitoring declared
	Active    bool     `json:"active_required"` // active-backup: an active member must exist
}

// BondExpectations snapshots the declared bonds in verification form —
// declaration-order naming, normalized declarations. Called after a
// successful render (every bond already passed Normalized), so the error
// return is defensive.
func BondExpectations(entries []NetworkEntry) ([]BondExpected, error) {
	var out []BondExpected
	seq := 0
	for _, e := range entries {
		if e.Bond == nil {
			continue
		}
		bond, err := e.Bond.Normalized()
		if err != nil {
			return nil, err
		}
		macs := make([]string, 0, len(bond.SlavesMACs))
		for _, m := range bond.SlavesMACs {
			macs = append(macs, strings.ToLower(m))
		}
		sort.Strings(macs)
		miimon := 0
		if v, declared := bond.Params["miimon"]; declared {
			if n, perr := strconv.Atoi(strings.TrimSpace(v)); perr == nil {
				miimon = n
			}
		}
		out = append(out, BondExpected{
			Name: BondName(seq), SlaveMACs: macs, Mode: bond.Mode,
			MIImon: miimon, Active: bond.Mode == "active-backup",
		})
		seq++
	}
	return out, nil
}

type NetVLAN struct {
	ID   int    `json:"id,omitempty"`
	Link string `json:"link,omitempty"` // resolved parent (bond0 or iface name)
}

type NetRoute struct {
	To  string `json:"to"`
	Via string `json:"via"`
}

// ScriptEntry is a user script hook (docs/04-install-spec.md §5 scripts).
type ScriptEntry struct {
	Stage        string // pre_install | post_install
	Shell        string // cmd | powershell — Windows dialects; Linux runs sh
	Inline       string // decoded from content_base64
	URL          string
	ExpectedExit []int
}

// RepoSpec is one declared package repository (docs/04-install-spec.md
// §5.6): name doubles as the config-file suffix, GPGKey pins trust when the
// mirror signs (an unsigned repo renders trusted — the operator declared
// it, the renderer records it). Suite/Components are apt-side only; yum
// repos ignore them.
type RepoSpec struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	GPGKey     string `json:"gpg_key_url,omitempty"`
	Suite      string `json:"suite,omitempty"`
	Components string `json:"components,omitempty"`
}

// AptSuite defaults a repo's suite from the distro when the spec omits it —
// the archive codename the renderer knows and the operator shouldn't have to
// repeat per repo.
func AptSuite(distro string) string {
	switch distro {
	case "ubuntu22":
		return "jammy"
	case "ubuntu24":
		return "noble"
	case "ubuntu26":
		return "resolute"
	case "debian12":
		return "bookworm"
	case "debian13":
		return "trixie"
	default:
		return ""
	}
}

// InstallInputs is everything a driver renders from. Inputs arrive resolved:
// storage selectors are concrete devices, the hostname is expanded, and the
// image source is dereferenced.
type InstallInputs struct {
	TaskToken   string
	MachineID   string
	Hostname    string
	ImageSource string // installer image URL (distro ISO; dd: whole-disk image URL)
	// ImageChecksum/ImageFormat carry the dd pathway's image facts
	// (docs/04-install-spec.md §5.45): checksum is the UNCOMPRESSED image's sha256
	// (the write verification compares the stream that hit the disk),
	// format is raw | raw.gz (busybox gunzip inline). Empty for iso distros.
	ImageChecksum string
	ImageFormat   string
	// ImageSizeBytes is the dd pathway's image size (read-back verification
	// span); carried by the artifact-library resolution (the registration's
	// size_bytes), absent on bare-inline specs.
	ImageSizeBytes   int64
	WindowsImageName string // windows: explicit /IMAGE/NAME override (empty = driver default)
	RootPassword     string // per-task random when spec asked for generate
	SSHPublicKeys    []string

	// Capabilities names the access capabilities to enable on the
	// installed system (windows: access.capabilities — "rdp", "winrm",
	// "ping"; default empty = none enabled). Opt-in per task: turning on
	// inbound management features of a fresh install is the operator's
	// security call, made explicitly per task.
	Capabilities []string

	// MediaLanguage is the installer media's own UI language, detected from
	// sources/lang.ini by provision (lang.ini token form, e.g. "zh-cn";
	// empty = unknown). The windows driver renders the international
	// components in this language — a value the media does not carry cannot
	// even load its setup resources. Other dialects ignore it.
	MediaLanguage string

	// PoolTreeURL, set for virtual-media kickstart rounds: the staged,
	// tokenless unpacked-tree URL the kickstart `url` command and inst.repo
	// point at. The selective RHEL9 boot CD carries no stage2/packages and
	// dracut cannot mount an NFS ISO file path — the tree over HTTP is the
	// only installable source shape there (prepare stages it pre-render).
	PoolTreeURL string

	BootDrive string         // resolved bootloader device
	Disks     []ResolvedDisk `json:"disks"`
	Network   []NetworkEntry `json:"network,omitempty"`
	Scripts   []ScriptEntry  `json:"scripts,omitempty"`
	// PackageSource carries the declared package repositories (docs
	// 04-install-spec.md §5.5): written into the installed system's
	// package manager config by the dialect renderer. Windows rejects the
	// whole block (no yum/apt semantics on an ISO-installed Windows).
	PackageSource []RepoSpec `json:"package_source,omitempty"`

	// AnswerBaseURL is the task-token URL base; the driver composes its own
	// answer file names on it (rocky9: /ks.cfg; ubuntu22: /user-data).
	AnswerBaseURL string
	CompleteURL   string // %post callback
	// AgentLogURL is the agent carrier's runtime-log sink (the
	// /render/{token}/agentlog endpoint): the agent ships its log tail here
	// while the install runs, so the task record shows the machine-side
	// view. Empty for the installer families — their syslog= kernel
	// argument covers the same need.
	AgentLogURL string

	// SyslogPort is the installer-log sink's UDP port (the netboot service's
	// MAMMOTH_PXE_SYSLOG_PORT). Drivers render it into syslog=/inst.syslog=
	// as host:port when off 514 — on a contested 514 a bare-host argument
	// silently feeds some other collector and the task logs stay empty.
	SyslogPort int
	// InstallConsole selects the console order for the installer kernel
	// arguments: "" /"serial" keeps SOL primary; "vga" flips it so the
	// subiquity TUI and failures face the graphical console (labs/KVM).
	InstallConsole string

	// Raid carries declarative RAID volumes (docs/09-roadmap.md M6):
	// software → kickstart raid lines; hardware → bound device discovered
	// by the configure_raid stage.
	Raid []ResolvedRaid `json:"raid,omitempty"`

	// Lvm carries declarative LVM volume groups (docs/04-install-spec.md
	// §5.1): fresh groups build at install time (anaconda volgroup/logvol,
	// curtin lvm_volgroup/lvm_partition, partman lvm recipe — the BMC has no
	// LVM concept, so no configure_raid stage); keep:vg groups adopt the
	// machine's existing one (--useexisting / preserve flags).
	Lvm []ResolvedVolgroup `json:"lvm,omitempty"`

	// DriftCheck enables the %pre layout drift guard (policy.verify_layout,
	// default true; docs/09-roadmap.md M4).
	DriftCheck bool

	// Netboot, non-nil when the submission pinned boot.strategy=pxe: the
	// driver shapes its netboot answer files and kernel args against the
	// network install source (docs/06-install-pipeline.md §3.3).
	Netboot *NetbootInputs

	// Installer is the resolved boot.installer declaration ("agent" when the
	// spec pinned the agent apply-image path, "" = driver default = the
	// setup.exe flow for windows). Windows-only today; other dialects reject
	// it at submit.
	Installer string

	// ExtraKernelArgs is the user-declared installer-environment kernel
	// arguments (boot.kernel_args, docs/04-install-spec.md §5.4): drivers
	// append the tokens verbatim to every boot line they compose (ISO and
	// netboot shapes). Token-validated before render — plain concatenation
	// is safe (no whitespace inside a token, no quoting metacharacters).
	// windows rejects the field.
	ExtraKernelArgs string
	// InstalledKernelArgs is the user-declared persistence set
	// (boot.installed_kernel_args): kickstart renders bootloader --append,
	// autoinstall/preseed write GRUB_CMDLINE_LINUX and re-run update-grub,
	// the agent appends to its grub.cfg menu line. windows rejects it.
	InstalledKernelArgs string
	// SpecializeXML is the sysprep Specialize.xml action file with the SpBcd
	// module stripped — provision extracts it from the prepared install.wim
	// for the windows agent apply path; the agent injects it back into the
	// applied wim (specialize's online BCD module fails on the pre-baked
	// store — real-hardware 9/22). Empty for other paths.
	SpecializeXML string
}

// ResolvedRaid is one RAID volume with resolved member devices.
type ResolvedRaid struct {
	Name    string   `json:"name"`
	Level   string   `json:"level"`   // 0 | 1 | 5 | 10
	Mode    string   `json:"mode"`    // software | hardware
	Members []string `json:"members"` // resolved member device names
	// MemberSerials parallels Members — the volume-creation capability
	// identifies drives by serial (controllers rename volumes; serials carry
	// the intent, docs/compat/huawei.md).
	MemberSerials []string `json:"member_serials,omitempty"`
	// BoundDevice: for hardware mode, the logical drive's discovered kernel
	// name (configure_raid binds it via re-inventory).
	BoundDevice string `json:"bound_device,omitempty"`
	// SizeBytes: the bound volume's capacity — %pre re-identifies non-kernel
	// bound names (controller-assigned LogicalDriveN) by size.
	SizeBytes int64 `json:"size_bytes,omitempty"`
	// VolumeSerial: the bound volume's SCSI serial from the refreshed
	// in-band snapshot — curtin (ubuntu) identifies drives by serial.
	VolumeSerial string              `json:"volume_serial,omitempty"`
	Partitions   []ResolvedPartition `json:"partitions,omitempty"`
}

// ResolvedVolgroup is one declarative LVM volume group with resolved PV
// devices (docs/04-install-spec.md §5.1). KeepVG marks the keep:vg mode: the
// machine's existing group is adopted as-is, Logvols is empty, and Preserved
// carries the declared mount intents (empty = protect-only adoption).
type ResolvedVolgroup struct {
	Name      string               `json:"name"`
	KeepVG    bool                 `json:"keep_vg,omitempty"`
	PVs       []ResolvedPV         `json:"pvs,omitempty"`
	Logvols   []ResolvedLogvol     `json:"logvols,omitempty"`
	Preserved []ResolvedPreserveLV `json:"preserved,omitempty"`
}

// ResolvedPV is one physical volume: a whole disk resolved by selector, a
// partition on one (keep:vg snapshot facts carry the partition number), or a
// declarative raid[] volume consumed whole (software arrays render as the PV
// themselves; hardware volumes bind to their discovered logical drive like
// partition targets do).
type ResolvedPV struct {
	// Disk-backed PV (empty Device when raid-backed).
	Device    string `json:"device,omitempty"`
	Serial    string `json:"serial,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	// PartitionNumber: the PV partition on the holding disk (keep:vg
	// snapshot fact); 0 = the PV is the whole device.
	PartitionNumber int `json:"partition_number,omitempty"`
	// Raid-backed PV — the array the PV rides on.
	RaidName         string   `json:"raid_name,omitempty"`
	RaidMode         string   `json:"raid_mode,omitempty"` // software | hardware
	RaidLevel        string   `json:"raid_level,omitempty"`
	RaidMembers      []string `json:"raid_members,omitempty"`
	RaidBoundDevice  string   `json:"raid_bound_device,omitempty"`
	RaidVolumeSerial string   `json:"raid_volume_serial,omitempty"`
	RaidSizeBytes    int64    `json:"raid_size_bytes,omitempty"`
}

// ResolvedLogvol is one logical volume of a fresh group. Grow (size "rest")
// fills the VG's remaining space — anaconda --grow, curtin omits size,
// partman clamps to the max.
type ResolvedLogvol struct {
	Name   string   `json:"name"`
	SizeMB int      `json:"size_mb,omitempty"`
	Grow   bool     `json:"grow,omitempty"`
	FS     string   `json:"fs"`
	Mount  string   `json:"mount,omitempty"`
	Flags  []string `json:"flags,omitempty"`
}

// ResolvedPreserveLV is one declared mount intent on an existing logical
// volume (keep:vg). SizeBytes carries the snapshot fact — curtin's
// lvm_partition preserve verification compares it.
type ResolvedPreserveLV struct {
	Name      string `json:"name"`
	Mount     string `json:"mount"`
	FS        string `json:"fs,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// MachineView is the machine context a renderer may consult (hardware facts
// only — the resolution of intent into concrete devices happens upstream).
type MachineView struct {
	ID       string
	Hostname string
	Hardware *bmc.HardwareView
}

// OSDriver is the distro dialect (docs/06-install-pipeline.md §5).
type OSDriver interface {
	Distro() string
	SupportedArchs() []Arch
	RenderAnswers(in InstallInputs, m MachineView) ([]AnswerFile, BootParams, error)
	KeepPartitionSupport() SupportLevel
}

// PXEDriver is the optional capability declaring a distro's network-boot
// (PXE/iPXE) support level for install submissions with boot.strategy=pxe
// (docs/06-install-pipeline.md §3.3, §6). Drivers that do not implement it
// are treated as SupportNone — third-party drivers keep compiling unchanged.
type PXEDriver interface {
	PXESupport() SupportLevel
}

// PXESupport reports a driver's network-boot support level.
func PXESupport(d OSDriver) SupportLevel {
	if p, ok := d.(PXEDriver); ok {
		return p.PXESupport()
	}
	return SupportNone
}

// FirmwareSupport declares which client firmware a distro's install media
// can boot (docs/08-data-model.md machines.pxe_firmware, docs/06-install-pipeline.md §6 boot 策略门禁).
type FirmwareSupport string

const (
	// FirmwareAll — BIOS + UEFI. The default: most distro media carries
	// both boot paths.
	FirmwareAll FirmwareSupport = "all"
	// FirmwareUEFIOnly — the media dropped its BIOS boot images upstream
	// (rocky10): a BIOS-firmware machine can neither PXE nor virtual-media
	// boot it, so the mismatch must be caught at submission.
	FirmwareUEFIOnly FirmwareSupport = "uefi_only"
	// FirmwareBIOSOnly — reserved; no driver member today.
	FirmwareBIOSOnly FirmwareSupport = "bios_only"
)

// FirmwareDriver is the optional capability declaring the distro media's
// firmware range. Drivers that do not implement it are treated as
// FirmwareAll — third-party drivers keep compiling unchanged (same pattern
// as PXEDriver).
type FirmwareDriver interface {
	FirmwareSupport() FirmwareSupport
}

// FirmwareSupportOf reports a driver's media firmware range.
func FirmwareSupportOf(d OSDriver) FirmwareSupport {
	if f, ok := d.(FirmwareDriver); ok {
		return f.FirmwareSupport()
	}
	return FirmwareAll
}

// Allows reports whether a client firmware can boot this media. fw is the
// observed option-93 label ("bios", "ia32", "uefi-x64", "uefi-arm64");
// ia32 counts as legacy BIOS-class (no UEFI).
func (f FirmwareSupport) Allows(fw string) bool {
	uefi := strings.HasPrefix(fw, "uefi")
	switch f {
	case FirmwareUEFIOnly:
		return uefi
	case FirmwareBIOSOnly:
		return !uefi
	default:
		return true
	}
}

// FamilyDriver is the optional capability reporting the distro's installer
// family ("kickstart", "autoinstall", "preseed", "agent") — the
// support-matrix surface telling API consumers which install path a distro
// rides. Family membership is a driver-level fact (how the dialect drives
// the installer), not per-distro data.
type FamilyDriver interface {
	Family() string
}

// FamilyOf reports a driver's installer family ("" when undeclared —
// third-party drivers keep compiling unchanged).
func FamilyOf(d OSDriver) string {
	if f, ok := d.(FamilyDriver); ok {
		return f.Family()
	}
	return ""
}

// UserFacingDriver is the optional capability marking a driver selectable
// as a distro in client surfaces (the console install wizard's distro
// dropdown). Pathway drivers that are frozen (bootc) or lack a matching
// client form model (alpine agent — the wizard's library/inline image
// section can't express a package-pool install) opt out: they stay
// registered and API-servable, and the support matrix keeps reporting
// them — only the surface carries user_facing=false so clients filter.
type UserFacingDriver interface {
	UserFacing() bool
}

// IsUserFacing reports whether a driver should surface as a selectable
// distro. Undeclared = user-facing (third-party drivers keep compiling
// and surfacing unchanged).
func IsUserFacing(d OSDriver) bool {
	if uf, ok := d.(UserFacingDriver); ok {
		return uf.UserFacing()
	}
	return true
}

// Registry routes specs to drivers by distro.
type Registry struct {
	mu      sync.RWMutex
	drivers map[string]OSDriver
}

func NewRegistry() *Registry { return &Registry{drivers: map[string]OSDriver{}} }

func (r *Registry) Register(d OSDriver) error {
	if d.Distro() == "" {
		return fmt.Errorf("render: driver without distro")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drivers[d.Distro()] = d
	return nil
}

// For returns the driver for a distro ("rocky9", "ubuntu22", …).
func (r *Registry) For(distro string) (OSDriver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.drivers[distro]
	if !ok {
		var known []string
		for k := range r.drivers {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("render: no driver for distro %q (known: %v)", distro, known)
	}
	return d, nil
}

// Distros lists registered distros (support matrix surface).
func (r *Registry) Distros() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.drivers))
	for k := range r.drivers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// FamilyCandidates returns the registered drivers whose names start with
// the given distro name, case-insensitive — the suggestion set for a
// family-level or misdetect name like "kylin"/"Kylin"/"rocky" (the images
// catalog stores the detect family, the spec needs the driver: the two
// namespaces drifted apart and "kylin" used to ride a whole render stage
// before dying with SCHEMA_UNKNOWN_DISTRO). nil when nothing matches.
func (r *Registry) FamilyCandidates(distro string) []string {
	fam := strings.ToLower(distro)
	if fam == "" {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []string
	for k := range r.drivers {
		if strings.HasPrefix(strings.ToLower(k), fam) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// CanonicalDistro maps a detection-classification (distro, version) pair —
// or an operator's hand-filled registration — onto the registered driver
// name the spec fills. The two namespaces had drifted: the catalog detects
// "kylin"+"v10" while the driver is "kylinv10", "rocky"+"9.8" while the
// driver is "rocky9" (A-step made the mismatch fail early with family
// candidates; this closes the gap at the source — the catalog's distro
// column now stores the name the spec can use verbatim). Resolution order:
// exact name (case-insensitive), the family joined with the version's
// leading number ("kylin"/"v10" → kylinv10, "rocky"/"9.8" → rocky9,
// "ubuntu"/"24.04.1" → ubuntu24, "debian"/"13.7.0" → debian13), the
// uos → uniontechos synonym, and finally the lower-cased input (the
// catalog convention is lowercase tokens — "Kylin" registrations normalize
// even without a version to join). Empty stays empty.
func (r *Registry) CanonicalDistro(distro, version string) string {
	if distro == "" {
		return distro
	}
	fam := strings.ToLower(distro)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.drivers[fam]; ok {
		return fam
	}
	if fam == "uos" {
		if _, ok := r.drivers["uniontechos"]; ok {
			return "uniontechos"
		}
	}
	if n := leadingVersionNumber(version); n != "" {
		// both family-name shapes exist in the registry: bare ("rocky9",
		// "ubuntu24") and v-prefixed ("kylinv10") — try both.
		for _, cand := range []string{fam + n, fam + "v" + n} {
			if _, ok := r.drivers[cand]; ok {
				return cand
			}
		}
	}
	return fam
}

// leadingVersionNumber extracts the first run of digits in the version —
// the major number the canonical family names carry ("v10" → "10",
// "9.8" → "9", "24.04.1" → "24"). Empty when the version carries none.
func leadingVersionNumber(version string) string {
	digits := ""
	for _, c := range version {
		if c >= '0' && c <= '9' {
			digits += string(c)
		} else if digits != "" {
			break
		}
	}
	return digits
}
