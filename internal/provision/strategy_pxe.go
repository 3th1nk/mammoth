package provision

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/3th1nk/mammoth/internal/bmc"
	"github.com/3th1nk/mammoth/internal/builder"
	"github.com/3th1nk/mammoth/internal/netboot"
	"github.com/3th1nk/mammoth/internal/obs"
	"github.com/3th1nk/mammoth/internal/render"
	"github.com/3th1nk/mammoth/internal/store"
)

// pxeStrategy boots the installer over the LAN: the distro ISO's boot files
// are extracted into a per-task HTTP boot tree, every NIC MAC of the
// machine is armed in the netboot registry, and the firmware is one-shot
// pointed at PXE. proxyDHCP + TFTP + iPXE (the netboot service) deliver the
// machine to the same kernel args the ISO path would bake in — the installer
// then pulls inst.repo / inst.ks exactly as before.
type pxeStrategy struct{ e *Executor }

func (s *pxeStrategy) name() bootStrategyName { return strategyPXE }

// prepare extracts the boot tree and registers the machine's NICs.
func (s *pxeStrategy) prepare(ctx context.Context, b *bootSession) error {
	e := s.e
	ictx, task := b.Ictx, b.Task
	driver, err := e.Render.For(b.Spec.Image.Distro)
	if err != nil {
		return classifiedErr("SCHEMA_UNKNOWN_DISTRO", false, "%s", err.Error())
	}
	carrier := render.NetbootInstallOfInputs(driver, b.Inputs)
	_, pool := render.NetbootInstallOf(driver)
	if err := requireDiskHeadroom(e.BootTreeDir, 3<<30); err != nil {
		return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false, "%s", err.Error())
	}
	// The dd pathway (docs/04-install-spec.md §5.45) has no distro ISO: the spec's
	// image.source is the whole-disk image URL and the MACHINE streams it
	// directly (checksum verified on the written stream) — the engine only
	// stages the alpine netboot carrier tree.
	isDD := b.Spec.Image.Distro == "dd"
	distroISO := ""
	if !isDD {
		distroISO, err = builder.EnsureISOVerified(ctx, b.Spec.Image.Source, b.Spec.Image.Checksum, e.MediaDir)
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"distro ISO fetch failed: %s", err.Error())
		}
	}
	treeDir := filepath.Join(e.BootTreeDir, ictx.Token)
	var tree builder.BootTree
	switch carrier {
	case render.NetbootCarrierDINetboot:
		// The ISO's d-i initrd is the cdrom flavour — useless over the wire.
		// The official netboot tarball is the deployment-configured carrier;
		// its initrd pulls installer components from the HTTP pool.
		if e.PXEDINetbootTarball == "" {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false,
				"%s PXE needs the d-i netboot tarball (set MAMMOTH_PXE_DI_NETBOOT) — the ISO's own initrd is the cdrom flavour and cannot fetch components over the network", b.Spec.Image.Distro)
		}
		tarball, terr := builder.EnsureISO(ctx, e.PXEDINetbootTarball, e.MediaWorkDir)
		if terr != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"d-i netboot tarball fetch failed: %s", terr.Error())
		}
		tree, err = builder.ExtractDINetboot(ctx, tarball, treeDir)
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"boot tree extraction failed: %s", err.Error())
		}
	case render.NetbootCarrierAlpineNetboot:
		// The agent install runtime (docs/12-agent-initramfs.md): the alpine
		// netboot tarball (shared with the ramdisk probe) is the carrier,
		// the distro ISO contributes its /apks package repo, and the agent's
		// apkovl overlay rides the tree. The driver's NetbootKernelArgs
		// reference these files by URL (modloop / apks / agent.apkovl.tar.gz).
		if e.ProbeAlpineNetboot == "" {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false,
				"%s PXE needs the alpine netboot tarball (set MAMMOTH_PROBE_ALPINE_NETBOOT) — the standard-ISO initramfs lacks the machine room's NIC drivers", b.Spec.Image.Distro)
		}
		tarball, terr := builder.EnsureISO(ctx, e.ProbeAlpineNetboot, e.MediaWorkDir)
		if terr != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"alpine netboot tarball fetch failed: %s", terr.Error())
		}
		// The alpine pilot's package pool is the distro ISO's own /apks; the
		// windows apply-image plan has no alpine ISO — its runtime tools
		// pool comes from the deployment-configured EXTENDED ISO
		// (MAMMOTH_WINDOWS_APPLY_ALPINE_ISO: sfdisk/partx/dosfstools/
		// python3 — the BCD pre-bake runs on python3).
		apksISO := distroISO
		switch {
		case b.Spec.Image.Distro == "bootc":
			// bootc runs podman — the extended pool is the pathway's hard
			// prerequisite (unconditional, unlike dd's seed/xz conditional).
			if e.WindowsApplyAlpineISO == "" {
				return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false,
					"bootc pathway needs the alpine extended ISO pool (set MAMMOTH_WINDOWS_APPLY_ALPINE_ISO) — podman (the pathway's prerequisite) is absent from the busybox runtime")
			}
			apksISO, terr = builder.EnsureISO(ctx, e.WindowsApplyAlpineISO, e.MediaWorkDir)
			if terr != nil {
				return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
					"bootc tools pool fetch failed: %s", terr.Error())
			}
		case isDD:
			// busybox-only runtime (dd/wget/gunzip/tee/sha256sum are
			// built-ins): no apks subtree — UNLESS the plan carries the
			// NoCloud seed, whose partition surgery needs sfdisk/dosfstools
			// from the extended alpine pool (the same tools the windows
			// agent apply path consumes).
			apksISO = ""
			needsPool := b.Spec.Image.Format == "raw.xz" // apk xz decompression
			for _, a := range b.Answers {
				if strings.Contains(a.Content, "MAMMOTH_SEED=1") {
					needsPool = true
					break
				}
			}
			if needsPool {
				if e.WindowsApplyAlpineISO == "" {
					return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false,
						"dd pathway needs the alpine extended ISO pool (set MAMMOTH_WINDOWS_APPLY_ALPINE_ISO) — the seed injection (sfdisk/dosfstools) or raw.xz decompression (apk xz) is absent from the busybox runtime")
				}
				apksISO, terr = builder.EnsureISO(ctx, e.WindowsApplyAlpineISO, e.MediaWorkDir)
				if terr != nil {
					return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
						"dd tools pool fetch failed: %s", terr.Error())
				}
			}
		case render.FamilyOf(driver) == "windows":
			if e.WindowsApplyAlpineISO == "" {
				return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", false,
					"windows agent apply needs the alpine extended ISO pool (set MAMMOTH_WINDOWS_APPLY_ALPINE_ISO) — python3/sfdisk/partx are absent from the windows media")
			}
			apksISO, terr = builder.EnsureISO(ctx, e.WindowsApplyAlpineISO, e.MediaWorkDir)
			if terr != nil {
				return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
					"windows apply alpine pool ISO fetch failed: %s", terr.Error())
			}
		}
		tree, err = builder.BuildAgentNetboot(ctx, builder.AgentNetbootOptions{
			TarballPath: tarball,
			ApksISOPath: apksISO,
			DestDir:     treeDir,
			Overlay:     []byte(b.Seed[builder.AgentOverlayName]),
		})
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"agent boot tree build failed: %s", err.Error())
		}
	case render.NetbootCarrierWimboot:
		// The Windows carrier (docs/compat/distros.md §windows): wimboot +
		// the media's own boot files, plus small per-task seed files baked
		// into boot.wim (autounattend.xml, mammoth/task.json). The gate is
		// shut (PXESupport none) until the SMB install source lands — this
		// branch serves the validated delivery chain behind it.
		seed := make(map[string]string, len(b.Answers))
		for _, a := range b.Answers {
			seed[a.Name] = a.Content
		}
		tree, err = builder.BuildWindowsWimboot(ctx, builder.WindowsWimbootOptions{
			ISOPath:  distroISO,
			DestDir:  treeDir,
			CacheDir: e.MediaDir,
			Seed:     seed,
		})
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"windows wimboot tree build failed: %s", err.Error())
		}
	default:
		tree, err = builder.ExtractBootFiles(ctx, "", distroISO, treeDir)
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"boot tree extraction failed: %s", err.Error())
		}
	}
	// The unpacked install source is a SHARED, content-addressed tree (the
	// pool store, MediaDir/pool-store/<sha256>): one unpack per image
	// content, reused across tasks — batch installs of one distro no longer
	// re-extract ~2.5G apiece. HTTP consumers fetch it via /netboot/store/,
	// NFS consumers (casper's nfsroot) mount the same path through the
	// MediaDir export. The d-i HTTP pool additionally gets its signed,
	// udeb-complete mirror staging inside the same tree (first build only —
	// visible means complete).
	switch pool {
	case render.NetbootPoolHTTP, render.NetbootPoolNFS, render.NetbootPoolPlain:
		sha, err := builder.FileSHA256(distroISO)
		if err != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"distro ISO hash failed: %s", err.Error())
		}
		poolDir, perr := EnsurePoolTree(ctx, e, distroISO, sha, pool, nil, 0)
		if perr != nil {
			return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
				"%s", perr.Error())
		}
		// Answer files AT THE POOL TREE ROOT: casper (ds=nocloud, the LOCAL
		// form) copies medium-root user-data/meta-data into the live env's
		// /var/lib/cloud/seed/nocloud at boot — the medium root is where
		// casper looks for the seed. The remote ds=nocloud-net URL form died
		// on install L2s where the live env had no usable route to the
		// engine (real-hardware: the live env held a DHCP lease but never
		// fetched the seed; subiquity fell back to the interactive language
		// picker). The pool tree's TTL sweep reclaims the per-task files
		// with the tree.
		// The PLAIN pool (kickstart) never takes this copy: its rendered
		// ks.cfg carries the root credential and stays behind the
		// unguessable /render/{token} URL instead (inst.ks=).
		if pool != render.NetbootPoolPlain {
			seedDir := poolDir
			for _, a := range b.Answers {
				dest := filepath.Join(seedDir, a.Name)
				if merr := os.MkdirAll(filepath.Dir(dest), 0o755); merr != nil {
					return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true, "%s", merr.Error())
				}
				if werr := os.WriteFile(dest, []byte(a.Content), 0o644); werr != nil {
					return classifiedErr("INSTALL_MEDIA_BUILD_FAILED", true,
						"seed file %s: %s", a.Name, werr.Error())
				}
			}
		}
	}

	// Arm every inventoried NIC: whichever the firmware actually boots is
	// a firmware-order decision mammoth doesn't see; UNIQUE(mac) keeps one
	// pending entry per NIC and release is by task.
	m, err := e.Machines.Get(ctx, task.MachineID)
	if err != nil {
		return err
	}
	var hw bmc.HardwareView
	_ = json.Unmarshal(m.Hardware, &hw)
	macs := macsFor(hw, b.Spec.Network)
	if len(macs) == 0 {
		return classifiedErr("NETBOOT_MAC_UNAVAILABLE", false,
			"machine %s has no NIC MAC in its inventory (re-run discover with redfish or inband_ssh) — PXE boot entries are keyed by MAC", task.MachineID)
	}
	for _, mac := range macs {
		args := b.Boot.KernelArgs
		if b.Boot.NetbootKernelArgs != "" {
			args = b.Boot.NetbootKernelArgs
		}
		args = bootifFor(args, mac)
		entry := &store.NetbootEntry{
			MAC: mac, TaskID: task.ID, MachineID: task.MachineID, Token: ictx.Token,
			Kind: "install", Kernel: tree.Kernel, Initrd: tree.Initrd,
			KernelArgs: args, Extra: tree.Extra,
		}
		if err := e.Netboot.Upsert(ctx, entry); err != nil {
			return classifiedErr("NETBOOT_REGISTER_FAILED", true,
				"netboot entry for %s: %s", mac, err.Error())
		}
	}
	ictx.BootStrategy = string(strategyPXE)
	ictx.Netboot = &netbootRecord{Token: ictx.Token, MACs: macs}
	e.Events.Append(ctx, "task", task.ID, "task.netboot_registered", map[string]any{
		"macs": macs, "kind": "install",
	})
	obs.FromContext(ctx).InfoContext(ctx, "netboot tree armed",
		"macs", len(macs), "kernel", tree.Kernel, "initrd", tree.Initrd,
		"kernel_args", b.Boot.NetbootKernelArgs)
	return nil
}

// nfsRootFor converts the NFS media base (nfs://host/export) into casper's
// nfsroot form (host:/export/<relPath> — the colon separator is what busybox
// nfsmount parses server from path; without it the mount reports "need a
// path"). relPath is export-relative (e.g. pool-store/<sha>/iso). Empty base
// → empty result: the NFS-pool drivers reject it at render/prepare time.
func nfsRootFor(mediaNFSBase, relPath string) string {
	if mediaNFSBase == "" || relPath == "" {
		return ""
	}
	u := strings.TrimPrefix(mediaNFSBase, "nfs://")
	u = strings.TrimSuffix(u, "/")
	host, export, ok := strings.Cut(u, "/")
	if !ok {
		return ""
	}
	return host + ":/" + export + "/" + relPath
}

// arm one-shot points the firmware at PXE and powers the machine. No media
// mount, no settle delay — the boot tree is already complete on this host's
// disk, so there is no out-of-band transfer tail to wait out.
//
// The power sequence matters: Huawei iBMC (6.41 / 2288H V5, wire-verified
// 2026-11-02) clears a pending One-time override on the power transition —
// set-while-on → off → on landed the machine on its local disk twice with
// zero PXE DISCOVER on the wire. iBMC's own docs configure one-time boot
// with the system powered down, so arm goes off → set → on.
func (s *pxeStrategy) arm(ctx context.Context, b *bootSession) error {
	e := s.e
	task := b.Task
	// Headless machines (docs/13-headless-design.md §4) have no BMC to
	// point at PXE and no power state to read — arm works from evidence
	// (WoL / in-band reboot / manual power-on, then a PXE sighting) instead
	// of the power sequence below.
	if m, merr := e.Machines.Get(ctx, task.MachineID); merr == nil && m.BMCProtocol == "none" {
		return e.armHeadless(ctx, b)
	}
	cred, addr, proto, ok := e.outOfBand(ctx, task)
	if !ok {
		return classifiedErr("CREDENTIAL_UNAVAILABLE", true, "machine or credential unavailable")
	}
	if _, err := e.BMC.Do(ctx, addr, cred, proto, "set_power", func(ctx context.Context, d bmc.Driver) (any, error) {
		return nil, d.SetPower(ctx, addr, cred, bmc.PowerOff)
	}); err != nil {
		return err
	}
	if err := awaitPowerOff(ctx, e, task, addr, cred, proto); err != nil {
		return err
	}
	if _, err := e.BMC.Do(ctx, addr, cred, proto, "set_boot_device", func(ctx context.Context, d bmc.Driver) (any, error) {
		return nil, d.SetBootDevice(ctx, addr, cred, bmc.BootPXE, true)
	}); err != nil {
		return err
	}
	if _, err := e.BMC.Do(ctx, addr, cred, proto, "set_power", func(ctx context.Context, d bmc.Driver) (any, error) {
		return nil, d.SetPower(ctx, addr, cred, bmc.PowerOn)
	}); err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := e.Jobs.RecordInstallProgress(ctx, task.ID, map[string]any{"booted_at": now}); err != nil {
		return err
	}
	obs.FromContext(ctx).InfoContext(ctx, "machine cold-booted into installer", "action", "off_set_on")
	return nil
}

// awaitPowerOff waits out the chassis power-down (PowerOn against a still
// running chassis is a silent no-op on several BMCs); proceeds after the
// deadline rather than failing — a forced power-on is harmless.
func awaitPowerOff(ctx context.Context, e *Executor, task *store.Task, addr string, cred bmc.Credentials, proto bmc.Protocol) error {
	deadline := time.Now().Add(45 * time.Second)
	for {
		ps, err := e.BMC.Do(ctx, addr, cred, proto, "power_state", func(ctx context.Context, d bmc.Driver) (any, error) {
			return d.PowerState(ctx, addr, cred)
		})
		if err == nil && ps.(bmc.PowerState) == bmc.PowerStateOff {
			return nil
		}
		if time.Now().After(deadline) {
			obs.FromContext(ctx).WarnContext(ctx, "power-off transition not observed in time; continuing",
				obs.FieldTaskID, task.ID)
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// release disarms the registry rows and removes the boot tree.
func (s *pxeStrategy) release(ctx context.Context, b *bootSession, reason string) {
	s.e.releasePXE(ctx, b.Task.ID, b.Ictx.Netboot.NetbootToken(), reason)
}

// macsFor collects the machine's PXE-able MACs: normalized inventory NICs,
// plus any MAC the spec's network entries match on (a static-net declaration
// names the NICs the operator cares about; it must never be narrower than
// what actually boots, so its MACs only ADD candidates).
func macsFor(hw bmc.HardwareView, network []networkView) []string {
	seen := map[string]bool{}
	var out []string
	add := func(mac string) {
		mac = netboot.NormalizeMAC(mac)
		if mac != "" && !seen[mac] {
			seen[mac] = true
			out = append(out, mac)
		}
	}
	for _, n := range network {
		if n.Match != nil {
			add(n.Match.MAC)
		}
	}
	for _, nic := range hw.NICs {
		add(nic.MAC)
	}
	return out
}

// NetbootToken is the boot-tree directory name (nil-safe).
func (r *netbootRecord) NetbootToken() string {
	if r == nil {
		return ""
	}
	return r.Token
}

// removeBootTree deletes a per-task boot tree under root (best effort).
func removeBootTree(root, token string) {
	if token == "" || token == "." || token == ".." || strings.ContainsAny(token, "/\\") {
		return
	}
	_ = os.RemoveAll(filepath.Join(root, token))
}

// requireDiskHeadroom refuses media builds when the boot-tree volume is
// nearly full: an ubuntu tree is ~2.5G and a full volume fails the extract
// half-written with an opaque xorriso error (2026-09-17 real-hardware: the
// third such disk-full killed a run mid-flight). 3GiB covers the biggest
// carrier (casper ISO unpack) plus pool staging headroom.
func requireDiskHeadroom(dir string, min int64) error {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return nil // unknown volume state: let the build try and fail honestly
	}
	free := int64(st.Bavail) * int64(st.Bsize)
	if free < min {
		return fmt.Errorf("boot-tree volume is low on space (%dMiB free, need %dMiB) — stale trees under %s are removed when their tasks end; restart mammoth to sweep orphans, or grow the volume",
			free>>20, min>>20, dir)
	}
	return nil
}

// bootifFor rewrites the BOOTIF argument in args to name the entry's own
// NIC (pxelinux 01-<dashed-mac> form): the BMC's one-time PXE picks
// whichever LOM it pleases on multi-port machines, and one args baked with
// a single MAC's BOOTIF hangs casper's ipconfig forever on the port that
// was not chosen (2026-10-30 on-site: both LOMs cabled, alternating rounds
// dead at the same initramfs line). Args without a BOOTIF gain one; BOOTIF
// always terminates its token, so the rewrite is a plain splice.
func bootifFor(args, mac string) string {
	dashed := "01-" + strings.ToLower(strings.NewReplacer(":", "-", ".", "-").Replace(mac))
	token := "BOOTIF=" + dashed
	i := strings.Index(args, "BOOTIF=")
	if i < 0 {
		if args == "" {
			return token
		}
		return args + " " + token
	}
	if j := strings.IndexByte(args[i:], ' '); j < 0 {
		return args[:i] + token
	}
	return args[:i] + token + args[i+strings.IndexByte(args[i:], ' '):]
}
