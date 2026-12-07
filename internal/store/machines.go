package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MachineRepo stores registered machines.
type MachineRepo struct{ db *sql.DB }

func NewMachineRepo(db *sql.DB) *MachineRepo { return &MachineRepo{db: db} }

func (r *MachineRepo) Create(ctx context.Context, m *Machine) error {
	labels, _ := json.Marshal(m.Labels)
	// protocol=none machines have no BMC credential; an empty string means
	// NULL — a literal "" would violate the credentials FK.
	var credID any
	if m.BMCCredentialID != "" {
		credID = m.BMCCredentialID
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO machines (id, labels, bmc_address, bmc_protocol, bmc_credential_id, ssh_credential_id, ssh_address)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		m.ID, labels, m.BMCAddress, m.BMCProtocol, credID, m.SSHCredentialID, m.SSHAddress)
	if isUniqueViolation(err) {
		return fmt.Errorf("%w: bmc address %q already registered", ErrConflict, m.BMCAddress)
	}
	if isForeignKeyViolation(err) {
		return fmt.Errorf("%w: referenced credential does not exist", ErrNotFound)
	}
	return err
}

func (r *MachineRepo) Get(ctx context.Context, id string) (*Machine, error) {
	row := r.db.QueryRowContext(ctx, machineSelect+` WHERE id = $1`, id)
	return scanMachine(row)
}

// ListFilter narrows machine listings (docs/03-api.md §4: state + labels
// equality, free-text q over the identity columns, cursor pagination).
type ListFilter struct {
	State    string
	Labels   []string // "k=v" pairs
	Q        string   // fuzzy term over id/bmc/serial/vendor/model/labels
	OrderBy  string   // created_at (default) | updated_at
	PageSize int
	Cursor   *Cursor
	Order    string // asc | desc
}

// Cursor is an opaque keyset continuation token. CreatedAt carries the sort
// column's timestamp — whatever order_by the page was requested with; the
// column itself rides the request, not the token.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

// likeTerm escapes LIKE metacharacters and wraps the term for ILIKE — the
// user's text matches literally, never as a pattern.
func likeTerm(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

func (r *MachineRepo) List(ctx context.Context, f ListFilter) ([]*Machine, *Cursor, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.State != "" {
		args = append(args, f.State)
		where = append(where, fmt.Sprintf("state = $%d", len(args)))
	}
	for _, kv := range f.Labels {
		k, v, _ := strings.Cut(kv, "=")
		args = append(args, json.RawMessage(fmt.Sprintf(`{"%s":"%s"}`, k, v)))
		where = append(where, fmt.Sprintf("labels @> $%d", len(args)))
	}
	if f.Q != "" {
		args = append(args, likeTerm(f.Q))
		n := len(args)
		where = append(where, fmt.Sprintf(
			"(id ILIKE $%d OR bmc_address ILIKE $%d OR serial_number ILIKE $%d"+
				" OR vendor ILIKE $%d OR model ILIKE $%d OR labels::text ILIKE $%d)",
			n, n, n, n, n, n))
	}
	// Keyset pagination keys on the requested sort column so order_by
	// actually orders (the contract has always offered updated_at).
	sortCol := "created_at"
	if f.OrderBy == "updated_at" {
		sortCol = "updated_at"
	}
	if f.Cursor != nil {
		args = append(args, f.Cursor.CreatedAt, f.Cursor.ID)
		op := "<"
		if f.Order == "asc" {
			op = ">"
		}
		where = append(where, fmt.Sprintf("(%s, id) %s ($%d, $%d)", sortCol, op, len(args)-1, len(args)))
	}
	order := "desc"
	if f.Order == "asc" {
		order = "asc"
	}
	limit := f.PageSize
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit+1)

	rows, err := r.db.QueryContext(ctx, machineSelect+
		" WHERE "+strings.Join(where, " AND ")+
		" ORDER BY "+sortCol+" "+order+", id "+order+
		fmt.Sprintf(" LIMIT $%d", len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var items []*Machine
	for rows.Next() {
		m, err := scanMachine(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		sortKey := last.CreatedAt
		if sortCol == "updated_at" {
			sortKey = last.UpdatedAt
		}
		next = &Cursor{CreatedAt: sortKey, ID: last.ID}
	}
	return items, next, nil
}

// Update mutates the mutable fields: labels, bmc address/protocol/credential,
// ssh credential (docs/03-api.md §2 PATCH semantics).
func (r *MachineRepo) Update(ctx context.Context, m *Machine) error {
	labels, _ := json.Marshal(m.Labels)
	// Same empty-string-is-NULL rule as Create: protocol=none machines
	// carry no BMC credential (credentials FK).
	var credID any
	if m.BMCCredentialID != "" {
		credID = m.BMCCredentialID
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE machines SET
		  labels = $2, bmc_address = $3, bmc_protocol = $4,
		  bmc_credential_id = $5, ssh_credential_id = $6, ssh_address = $7, updated_at = now()
		WHERE id = $1`,
		m.ID, labels, m.BMCAddress, m.BMCProtocol, credID, m.SSHCredentialID, m.SSHAddress)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: bmc address %q already registered", ErrConflict, m.BMCAddress)
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// BatchUpdateLabels applies one add/remove label set to many machines in a
// single transaction — all-or-nothing (docs/04 §A5): any unknown id rejects
// the whole batch and nothing is written. Every named row is locked up
// front, so concurrent label edits serialize instead of interleaving.
// Per machine, remove deletes by key (missing keys are a no-op) and add
// upserts its pairs; SQL-side remove runs first, so a key present in both
// would let add win — the handler rejects that combination before the store
// sees it. Returns fresh snapshots in request order.
func (r *MachineRepo) BatchUpdateLabels(ctx context.Context, ids []string, add map[string]string, remove []string) ([]*Machine, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM machines WHERE id = ANY($1) FOR UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	found := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		found[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, id := range ids {
		if !found[id] {
			return nil, fmt.Errorf("%w: machine %q not found", ErrNotFound, id)
		}
	}

	addJSON, _ := json.Marshal(add)
	if add == nil {
		addJSON = []byte(`{}`)
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `
			UPDATE machines
			SET labels = (labels - $2::text[]) || $3::jsonb, updated_at = now()
			WHERE id = $1`, id, remove, addJSON); err != nil {
			return nil, err
		}
	}

	out := make([]*Machine, 0, len(ids))
	rows, err = tx.QueryContext(ctx, machineSelect+` WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := make(map[string]*Machine, len(ids))
	for rows.Next() {
		m, err := scanMachine(rows)
		if err != nil {
			return nil, err
		}
		byID[m.ID] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		out = append(out, byID[id])
	}
	return out, tx.Commit()
}

// Delete deregisters a machine (docs/03-api.md §2). Machine-scoped records
// go with it (migration 00010: layout snapshots and task rows CASCADE;
// job shells and events stay for audit).
func (r *MachineRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM machines WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ProbeResult carries discovery backfill for a machine.
type ProbeResult struct {
	Vendor          *string
	Model           *string
	SerialNumber    *string
	FirmwareVersion *string
	Hardware        json.RawMessage
	Firmware        json.RawMessage
	PowerState      string
	State           string
	LastError       *ErrorInfo
}

// UpdateProbeResult backfills probe results — the discover flow writes here.
// Absent identity fields keep their previous value (COALESCE semantics).
// SetSSHAddress updates the machine's in-band address (the post-install
// completion report knows the machine's live address as the source of the
// request — the one fact no spec or snapshot can guarantee, since addressing
// may be DHCP, reserved or declared).
func (r *MachineRepo) SetSSHAddress(ctx context.Context, id, addr string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET ssh_address = $2, updated_at = now() WHERE id = $1`, id, addr)
	return err
}

func (r *MachineRepo) UpdateProbeResult(ctx context.Context, id string, p ProbeResult) error {
	var hw any
	if len(p.Hardware) > 0 {
		hw = []byte(p.Hardware)
	}
	var fw any
	if len(p.Firmware) > 0 {
		fw = []byte(p.Firmware)
	}
	var le any
	if p.LastError != nil {
		b, _ := json.Marshal(p.LastError)
		le = b
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET
		  vendor = COALESCE($2, vendor),
		  model = COALESCE($3, model),
		  serial_number = COALESCE($4, serial_number),
		  firmware_version = COALESCE($5, firmware_version),
		  hardware = COALESCE($6, hardware),
		  firmware = COALESCE($10, firmware),
		  power_state = $7,
		  state = $8,
		  last_error = $9,
		  updated_at = now()
		WHERE id = $1`,
		id, p.Vendor, p.Model, p.SerialNumber, p.FirmwareVersion, hw,
		p.PowerState, p.State, le, fw)
	return err
}

// SetLastError records a classified failure on the machine.
func (r *MachineRepo) SetError(ctx context.Context, id string, state string, lastErr *ErrorInfo) error {
	var le any
	if lastErr != nil {
		b, _ := json.Marshal(lastErr)
		le = b
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET state = $2, last_error = $3, updated_at = now() WHERE id = $1`,
		id, state, le)
	return err
}

// SetPowerState persists an observed/assumed power state.
func (r *MachineRepo) SetPowerState(ctx context.Context, id, powerState string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET power_state = $2, updated_at = now() WHERE id = $1`, id, powerState)
	return err
}

// LatestLayout returns the newest layout snapshot content (snapshots are
// immutable, append-only — docs/08-data-model.md iron rule 2).
func (r *MachineRepo) LatestLayout(ctx context.Context, machineID string) (json.RawMessage, time.Time, error) {
	var content []byte
	var captured time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT content, captured_at FROM layout_snapshots
		WHERE machine_id = $1 ORDER BY captured_at DESC, id DESC LIMIT 1`, machineID).
		Scan(&content, &captured)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return json.RawMessage(content), captured, nil
}

// LatestLayoutBySource is LatestLayout constrained to one capture source —
// the ramdisk discover flow waits on it (the probe report endpoint writes
// the snapshot; the waiting task polls for one newer than its baseline).
func (r *MachineRepo) LatestLayoutBySource(ctx context.Context, machineID, source string) (json.RawMessage, time.Time, error) {
	var content []byte
	var captured time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT content, captured_at FROM layout_snapshots
		WHERE machine_id = $1 AND source = $2
		ORDER BY captured_at DESC, id DESC LIMIT 1`, machineID, source).
		Scan(&content, &captured)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	return json.RawMessage(content), captured, nil
}

const machineSelect = `
	SELECT id, labels, bmc_address, bmc_protocol, bmc_credential_id, ssh_credential_id, ssh_address,
	       vendor, model, serial_number, firmware_version, hardware, firmware,
	       power_state, state, last_error, created_at, updated_at,
	       pxe_firmware, pxe_last_seen_at, bios_profile_id
	FROM machines`

type rowScanner interface{ Scan(dest ...any) error }

func scanMachine(row rowScanner) (*Machine, error) {
	var m Machine
	var labels []byte
	// bmc_credential_id is NULL for protocol=none machines (headless,
	// migration 00011) — same nullable treatment as its ssh sibling.
	var bmcCred, sshCred, vendor, model, serial, firmware sql.NullString
	var hardware, lastError, firmwareList []byte
	var sshAddr sql.NullString
	var pxeFirmware sql.NullString
	var pxeSeen sql.NullTime
	var biosProfile sql.NullString
	err := row.Scan(
		&m.ID, &labels, &m.BMCAddress, &m.BMCProtocol, &bmcCred, &sshCred, &sshAddr,
		&vendor, &model, &serial, &firmware, &hardware, &firmwareList,
		&m.PowerState, &m.State, &lastError, &m.CreatedAt, &m.UpdatedAt,
		&pxeFirmware, &pxeSeen, &biosProfile,
	)
	if err == nil {
		m.SSHAddress = sshAddr.String
		m.BMCCredentialID = bmcCred.String
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(labels, &m.Labels)
	m.SSHCredentialID = nullStrPtr(sshCred)
	ptr := func(s sql.NullString) *string {
		if !s.Valid {
			return nil
		}
		v := s.String
		return &v
	}
	m.Vendor, m.Model, m.SerialNumber, m.FirmwareVersion = ptr(vendor), ptr(model), ptr(serial), ptr(firmware)
	if pxeFirmware.Valid {
		v := pxeFirmware.String
		m.PXEFirmware = &v
	}
	if pxeSeen.Valid {
		t := pxeSeen.Time
		m.PXELastSeenAt = &t
	}
	if biosProfile.Valid {
		v := biosProfile.String
		m.BIOSProfileID = &v
	}
	if len(hardware) > 0 {
		m.Hardware = json.RawMessage(hardware)
	}
	if len(firmwareList) > 0 {
		m.Firmware = json.RawMessage(firmwareList)
	}
	if len(lastError) > 0 {
		var ei ErrorInfo
		if json.Unmarshal(lastError, &ei) == nil {
			m.LastError = &ei
		}
	}
	return &m, nil
}

func nullStrPtr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	v := s.String
	return &v
}

// SetState moves the machine lifecycle state (registering → discovering →
// ready | error); the discover flow writes through here.
func (r *MachineRepo) SetState(ctx context.Context, id, state string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET state = $2, updated_at = now() WHERE id = $1`, id, state)
	return err
}

// SaveLayout appends an immutable layout snapshot and prunes history to the
// retention window in the same transaction (docs/08-data-model.md: snapshots
// are append-only; docs/05-inventory.md §5: newest N versions per machine).
func (r *MachineRepo) SaveLayout(ctx context.Context, machineID, source string, content json.RawMessage, keep int) (int64, error) {
	if keep <= 0 {
		keep = 10
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var id int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO layout_snapshots (machine_id, source, content, captured_at)
		VALUES ($1, $2, $3, now())
		RETURNING id`, machineID, source, content).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM layout_snapshots
		WHERE machine_id = $1 AND id NOT IN (
		  SELECT id FROM layout_snapshots WHERE machine_id = $1
		  ORDER BY captured_at DESC, id DESC LIMIT $2
		)`, machineID, keep); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// SaveAcceptance persists an acceptance report and prunes the machine's
// history to a rolling window (layout_snapshots' discipline — evidence
// accumulates, the volume must not).
func (r *MachineRepo) SaveAcceptance(ctx context.Context, rep *AcceptanceReport) error {
	if rep.ID == "" {
		rep.ID = NewID("acc_")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	content := map[string]any{"checks": rep.Checks, "system": rep.System}
	raw, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO acceptance_reports (id, machine_id, task_id, verdict, content, captured_at)
		VALUES ($1, $2, $3, $4, $5, now())`,
		rep.ID, rep.MachineID, rep.TaskID, rep.Verdict, raw); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM acceptance_reports
		WHERE machine_id = $1 AND id NOT IN (
		  SELECT id FROM acceptance_reports WHERE machine_id = $1
		  ORDER BY captured_at DESC, id DESC LIMIT 10
		)`, rep.MachineID); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveDecommissionReport persists the decommission evidence and prunes the
// machine's history to the rolling window (acceptance_reports' discipline).
func (r *MachineRepo) SaveDecommissionReport(ctx context.Context, rep *DecommissionReport) error {
	if rep.ID == "" {
		rep.ID = NewID("dc_")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO decommission_reports (id, machine_id, task_id, content, captured_at)
		VALUES ($1, $2, $3, $4, now())`,
		rep.ID, rep.MachineID, rep.TaskID, rep.Content); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM decommission_reports
		WHERE machine_id = $1 AND id NOT IN (
		  SELECT id FROM decommission_reports WHERE machine_id = $1
		  ORDER BY captured_at DESC, id DESC LIMIT 10
		)`, rep.MachineID); err != nil {
		return err
	}
	return tx.Commit()
}

// LatestDecommissionReportByMachine returns the machine's newest
// decommission evidence (ErrNotFound when none exists — the machine has
// never been through the terminal flow).
func (r *MachineRepo) LatestDecommissionReportByMachine(ctx context.Context, machineID string) (*DecommissionReport, error) {
	var row struct {
		ID         string
		TaskID     string
		Content    []byte
		CapturedAt time.Time
	}
	err := r.db.QueryRowContext(ctx, `
		SELECT id, task_id, content, captured_at FROM decommission_reports
		WHERE machine_id = $1
		ORDER BY captured_at DESC, id DESC LIMIT 1`, machineID).
		Scan(&row.ID, &row.TaskID, &row.Content, &row.CapturedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &DecommissionReport{
		ID: row.ID, MachineID: machineID, TaskID: row.TaskID,
		Content: json.RawMessage(row.Content), CapturedAt: row.CapturedAt,
	}, nil
}

// LatestAcceptanceByMachine returns the machine's newest acceptance report
// (the read face's backing query; ErrNotFound when none exists yet).
func (r *MachineRepo) LatestAcceptanceByMachine(ctx context.Context, machineID string) (*AcceptanceReport, error) {
	var row struct {
		ID         string
		TaskID     string
		Verdict    string
		Content    []byte
		CapturedAt time.Time
	}
	err := r.db.QueryRowContext(ctx, `
		SELECT id, task_id, verdict, content, captured_at FROM acceptance_reports
		WHERE machine_id = $1
		ORDER BY captured_at DESC, id DESC LIMIT 1`, machineID).
		Scan(&row.ID, &row.TaskID, &row.Verdict, &row.Content, &row.CapturedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var content struct {
		Checks []AcceptanceCheck `json:"checks"`
		System json.RawMessage   `json:"system"`
	}
	_ = json.Unmarshal(row.Content, &content)
	return &AcceptanceReport{
		ID: row.ID, MachineID: machineID, TaskID: row.TaskID,
		Verdict: row.Verdict, Checks: content.Checks, System: content.System,
		CapturedAt: row.CapturedAt,
	}, nil
}

// SetBiosProfile assigns (or clears, nil) the machine's BIOS baseline
// profile. The profile's existence is caller-verified (the API layer's
// FK-shape check); the DB FK is the second net.
func (r *MachineRepo) SetBiosProfile(ctx context.Context, machineID string, profileID *string) error {
	if profileID == nil {
		_, err := r.db.ExecContext(ctx, `
			UPDATE machines SET bios_profile_id = NULL, updated_at = now() WHERE id = $1`, machineID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET bios_profile_id = $2, updated_at = now() WHERE id = $1`, machineID, *profileID)
	return err
}

// SetHardware replaces the stored hardware view (used by in-band link
// refresh, which merges NIC facts into the redfish-collected view).
func (r *MachineRepo) SetHardware(ctx context.Context, id string, hardware json.RawMessage) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines SET hardware = $2, updated_at = now() WHERE id = $1`, id, hardware)
	return err
}

// ObservePXE records a PXE responder sighting for the machine owning this
// NIC MAC: the firmware architecture it announced (DHCP option 93) and the
// sighting time. The MAC lives inside the hardware view's nics array, so the
// match is a jsonb membership test with separators stripped on both sides —
// Redfish and the PXE wire spell MACs differently. Returns false when no
// machine claims the MAC (unknown devices have no record to observe yet;
// their zero-registration entry point is roadmap territory).
func (r *MachineRepo) ObservePXE(ctx context.Context, mac, firmware string) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE machines
		SET pxe_firmware = $2, pxe_last_seen_at = now(), updated_at = now()
		WHERE jsonb_typeof(hardware->'nics') = 'array'
		  AND EXISTS (
		      SELECT 1 FROM jsonb_array_elements(hardware->'nics') AS n
		      WHERE regexp_replace(lower(n->>'mac'), '[:.-]', '', 'g')
		          = regexp_replace(lower($1), '[:.-]', '', 'g'))`,
		mac, firmware)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// HasMAC reports whether a NIC MAC belongs to a registered machine — the
// read-only half of ObservePXE's jsonb match. The pending ingestion paths
// (edge observation feed, iPXE script fallback, enrollment report) use it
// to keep already-registered machines out of the zero-registration ledger.
func (r *MachineRepo) HasMAC(ctx context.Context, mac string) (bool, error) {
	var owned bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM machines
			WHERE jsonb_typeof(hardware->'nics') = 'array'
			  AND EXISTS (
			      SELECT 1 FROM jsonb_array_elements(hardware->'nics') AS n
			      WHERE regexp_replace(lower(n->>'mac'), '[:.-]', '', 'g')
			          = regexp_replace(lower($1), '[:.-]', '', 'g')))`, mac).Scan(&owned)
	return owned, err
}

// SetPXEObservation seeds the PXE observation columns directly, by machine
// id — the claim path (docs/11-pxe-walkthrough.md): a freshly registered machine
// has no hardware view yet, so the pending sighting's facts are attached
// explicitly. NULL arguments leave the existing value untouched.
func (r *MachineRepo) SetPXEObservation(ctx context.Context, id string, firmware *string, seen *time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE machines
		SET pxe_firmware = COALESCE($2, pxe_firmware),
		    pxe_last_seen_at = COALESCE($3, pxe_last_seen_at),
		    updated_at = now()
		WHERE id = $1`, id, firmware, seen)
	return err
}
