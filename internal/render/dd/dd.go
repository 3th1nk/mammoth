// Package dd implements the OSDriver for image-direct-write installs
// (docs/04-install-spec.md §5.45): the machine boots the agent initramfs
// (docs/12, third payload — same alpine netboot tarball + apkovl overlay as
// the alpine pilot and the windows apply-image path) and streams a
// pre-built whole-disk image onto the target device (wget | gunzip | tee |
// sha256sum — single pass, checksum verified on the bytes that hit the
// disk). The image carries its own partition table/ESP and the target OS;
// the engine contributes intent-free transport here — firstboot intent
// (identity/network/access) rides a NoCloud seed in slice 2 and is honestly
// rejected until then (docs/security-baseline posture: gates at render,
// never silent).
package dd

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/3th1nk/mammoth/internal/render"
)

type Driver struct {
	distro string
}

func New(distro string) *Driver { return &Driver{distro: distro} }

func (d *Driver) Distro() string { return d.distro }
func (d *Driver) SupportedArchs() []render.Arch {
	return []render.Arch{render.ArchAMD64, render.ArchARM64}
}

// Family: its own family — the verify_ready short-circuit keys on it (the
// completion report from the agent env IS the verification surface: the
// image's first boot is the image's own business, not a mammoth pipeline).
func (d *Driver) Family() string { return "dd" }

// KeepPartitionSupport: the target disk is consumed whole by the image —
// there is nothing to keep.
func (d *Driver) KeepPartitionSupport() render.SupportLevel { return render.SupportNone }

// PXESupport: full — same alpine netboot carrier as the agent pilot
// (tarball + modloop + apkovl over HTTP, busybox-only runtime: no apks).
func (d *Driver) PXESupport() render.SupportLevel { return render.SupportFull }

func (d *Driver) NetbootCarrier() render.NetbootCarrier { return render.NetbootCarrierAlpineNetboot }

// NetbootPool: none — the runtime is busybox-only (dd/wget/gunzip/tee/
// sha256sum are all built-ins); no apks subtree in the boot tree.
func (d *Driver) NetbootPool() render.NetbootPool { return render.NetbootPoolNone }

// AgentInstaller: the boot carrier must add the agent apkovl overlay to the
// boot media.
func (d *Driver) AgentInstaller() bool { return true }

// planName is the runtime's scan target (find_plan in the shared agent
// runtime script looks for agent-plan.sh — one overlay, every payload).
const planName = "agent-plan.sh"

// RenderAnswers produces the dd plan (sh) and the boot parameters. The plan
// is pure data declarations — the runtime's dd branch consumes them.
func (d *Driver) RenderAnswers(in render.InstallInputs, m render.MachineView) ([]render.AnswerFile, render.BootParams, error) {
	if err := validate(in); err != nil {
		return nil, render.BootParams{}, fmt.Errorf("%s: %w", d.distro, err)
	}
	base := strings.TrimSuffix(in.AnswerBaseURL, "/")

	seed, err := seedPlanVars(in)
	if err != nil {
		return nil, render.BootParams{}, err
	}
	sh := renderSH(in) + seed
	// Both carriers rely on the engine-staged tool pool (alpine_repo) for
	// the seed partition surgery / xz: on PXE it rides the netboot tree, on
	// vMedia the virtualmedia strategy stages the same subtree under the
	// task's netboot path (the ISO boot line points there). The agent plan
	// and the apkovl overlay ride the ISO root on vMedia (find_plan scans
	// the media root) — booting is offline, only the tool pool is remote.
	isoArgs := isoKernelArgs + " alpine_repo=" + strings.TrimSuffix(base, "/render/"+in.TaskToken) + "/netboot/files/" + in.TaskToken + "/apks"
	return []render.AnswerFile{
			{Name: planName, Content: sh},
		}, render.BootParams{
			AnswerURL: base + "/" + planName,
			// The runtime reports applied and reboots by itself (the image's
			// first boot needs no engine nudge) — the completion tail must
			// not cycle a machine that is already booting its new image.
			InstallerAutoReboot: true,
			KernelArgs:          render.WithExtraArgs(isoArgs, in.ExtraKernelArgs),
			NetbootKernelArgs:   render.WithExtraArgs(netbootKernelArgs(in, seed != ""), in.ExtraKernelArgs),
		}, nil
}

// isoKernelArgs boots the agent from a repacked ISO (unused on the PXE-only
// pathway today; kept in the same shape as the agent driver's).
const isoKernelArgs = "modules=loop,squashfs,sd-mod,usb-storage,ext4,vfat console=tty0 console=ttyS0,115200"

// netbootKernelArgs boots the agent over PXE: early DHCP, the network
// modloop, the apkovl overlay and the plan base — the agent carrier's URL
// derivation. alpine_repo rides ONLY with seed intent (the CIDATA partition
// needs sfdisk/mkfs.vfat from the extended alpine pool, which prepare stages
// into the tree's apks subtree exactly then); without it the runtime is
// busybox-only and the tree has no apks.
func netbootKernelArgs(in render.InstallInputs, withSeed bool) string {
	base := strings.TrimSuffix(in.AnswerBaseURL, "/")
	ext := strings.TrimSuffix(base, "/render/"+in.TaskToken)
	files := ext + "/netboot/files/" + in.TaskToken
	args := "modules=loop,squashfs,sd-mod,usb-storage console=ttyS0,115200 console=tty0 ip=dhcp"
	args += " modloop=" + files + "/modloop"
	args += " apkovl=" + files + "/agent.apkovl.tar.gz"
	args += " mammoth_base=" + base
	if withSeed {
		args += " alpine_repo=" + files + "/apks"
	}
	return args
}

// validate rejects what the dd pathway cannot express at the transport
// level (input-visible only — spec-level intent gates live in provision's
// validateDD where the raw spec is at hand): the whole-disk image owns the
// target, and the stream verification needs the declared checksum.
func validate(in render.InstallInputs) error {
	if in.ImageSource == "" {
		return fmt.Errorf("image.source is required (http(s) URL of the whole-disk image)")
	}
	if !strings.HasPrefix(in.ImageSource, "http://") && !strings.HasPrefix(in.ImageSource, "https://") {
		return fmt.Errorf("image.source must be http(s) — the machine streams the image directly (file:// exists only on the engine host)")
	}
	if in.ImageChecksum == "" {
		return fmt.Errorf("image.checksum is required — the write is verified by sha256 of the stream that hit the disk (uncompressed-image hash)")
	}
	if len(in.Disks) != 1 {
		return fmt.Errorf("dd takes exactly one target disk selector; got %d", len(in.Disks))
	}
	d := in.Disks[0]
	if len(d.Partitions) > 0 {
		return fmt.Errorf("dd writes the whole disk — the image carries its own partition table; declare no partitions on the target")
	}
	if _, err := seedFiles(in); err != nil {
		return err // seed surface gates: bond/vlan/MAC-match, at render time
	}
	return nil
}

// renderSH emits the data declarations the agent runtime sources: one line
// per fact, quote-safe (the agent plan's executable face).
func renderSH(in render.InstallInputs) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# mammoth dd plan — task %s / machine %s\n", in.TaskToken, in.MachineID)
	fmt.Fprintf(&b, "MAMMOTH_DD_MODE=1\n")
	fmt.Fprintf(&b, "MAMMOTH_DD_URL=%s\n", shQuote(in.ImageSource))
	// The checksum arrives in the contract form "sha256:<hex>" (the
	// artifact-library resolution and the spec field share it) — the runtime
	// compares against sha256sum's bare hex, so the prefix is stripped here.
	fmt.Fprintf(&b, "MAMMOTH_DD_SHA256=%s\n", shQuote(strings.ToLower(strings.TrimPrefix(in.ImageChecksum, "sha256:"))))
	fmt.Fprintf(&b, "MAMMOTH_DD_FORMAT=%s\n", shQuote(in.ImageFormat))
	fmt.Fprintf(&b, "MAMMOTH_DD_TARGET=%s\n", shQuote(in.Disks[0].Device))
	// SizeBytes feeds the runtime's kernel-name resolution: controller names
	// (LogicalDriveN) exist only in the inventory — the kernel name is a
	// machine-side fact (docs/compat/huawei.md 鸿沟, the resolver idiom).
	fmt.Fprintf(&b, "MAMMOTH_DD_SIZE_BYTES=%s\n", fmt.Sprintf("%d", in.Disks[0].SizeBytes))
	// ImageBytes feeds the runtime's read-back verification (the write is
	// only proven when the DISK hashes to the declared digest). Carried by
	// the artifact-library resolution; bare-inline specs omit it and the
	// stream hash stands alone. EMITTED ONLY WHEN NON-ZERO: a "0" line
	// passes the runtime's non-empty guard and trips a zero-byte read-back
	// (sha of the empty string) — every bare-inline dd boot would fail
	// verification exactly there (office-PC 2026-11-16, four rounds).
	if in.ImageSizeBytes > 0 {
		fmt.Fprintf(&b, "MAMMOTH_DD_IMAGE_BYTES=%d\n", in.ImageSizeBytes)
	}
	fmt.Fprintf(&b, "MAMMOTH_COMPLETE_URL=%s\n", shQuote(in.CompleteURL))
	fmt.Fprintf(&b, "MAMMOTH_LOG_URL=%s\n", shQuote(in.AgentLogURL))
	return b.String()
}

// randomSalt is the crypt hash salt source (8 random bytes, hex form).
func randomSalt() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "mammoth0" // deterministic fallback — worst case a weaker salt
	}
	return hex.EncodeToString(b)
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
