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

// JobRepo persists jobs, tasks and stages. Job creation and task mutation
// shape the consistency rules from docs/08-data-model.md:
//   - creation of a job, its tasks and stage rows is one transaction;
//   - task state advances only via CAS updates (optimistic lock on
//     stage_index/state), so a stale owner can never resurrect progress;
//   - job summary is materialized from tasks, never incremented piecemeal.
type JobRepo struct{ db *sql.DB }

func NewJobRepo(db *sql.DB) *JobRepo { return &JobRepo{db: db} }

// CreateJobInput is everything a creating POST writes in one transaction.
type CreateJobInput struct {
	Job        *Job
	TaskIDs    []string // parallel to MachineIDs; task i belongs to machine i
	MachineIDs []string
	Stages     []string // flow stage names, persisted per task (docs/02-architecture.md §2.1)
	// TaskContexts carries per-task initial context (install jobs: task
	// token); nil entries initialize to {}.
	TaskContexts []json.RawMessage
	// TaskInitials carries per-task initial state/error — submit-side
	// validation failures (e.g. LAYOUT_SNAPSHOT_REQUIRED) mark the task
	// failed at creation without blocking sibling machines
	// (docs/04-install-spec.md §5.1). Parallel arrays; nil = pending.
	TaskInitials []TaskInit
}

// TaskInit is a task's submit-time state (see CreateJobInput).
type TaskInit struct {
	State string
	Error *ErrorInfo
}

func (r *JobRepo) CreateJobWithTasks(ctx context.Context, in CreateJobInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	policy, _ := json.Marshal(in.Job.Policy)
	summary, _ := json.Marshal(DefaultSummary(len(in.MachineIDs)))
	request := in.Job.Request
	if request == nil {
		request = json.RawMessage(`{}`)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO jobs (id, type, request, action, spec_resolved, policy, idempotency_key, state, summary, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'pending',$8,$9)`,
		in.Job.ID, in.Job.Type, request, in.Job.Action, in.Job.SpecResolved,
		policy, in.Job.IdempotencyKey, summary, in.Job.CreatedBy)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: idempotency key replay", ErrIdempotentHit)
		}
		return err
	}

	for i, mid := range in.MachineIDs {
		tid := in.TaskIDs[i]
		tctx := []byte(`{}`)
		if i < len(in.TaskContexts) && len(in.TaskContexts[i]) > 0 {
			tctx = in.TaskContexts[i]
		}
		initState, initErr := "pending", (*ErrorInfo)(nil)
		if i < len(in.TaskInitials) {
			if in.TaskInitials[i].State != "" {
				initState = in.TaskInitials[i].State
			}
			initErr = in.TaskInitials[i].Error
		}
		var initErrRaw any
		if initErr != nil {
			b, _ := json.Marshal(initErr)
			initErrRaw = b
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO tasks (id, job_id, machine_id, state, flow_name, context, error, finished_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,
			  CASE WHEN $4 IN ('failed','canceled') THEN now() END)`,
			tid, in.Job.ID, mid, initState, in.Job.FlowName(), tctx, initErrRaw); err != nil {
			return err
		}
		for seq, name := range in.Stages {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO task_stages (task_id, seq, name, state) VALUES ($1,$2,$3,'pending')`,
				tid, seq, name); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// DefaultSummary returns the initial per-state task counts.
func DefaultSummary(total int) map[string]int {
	return map[string]int{"total": total, "pending": total, "running": 0,
		"succeeded": 0, "failed": 0, "interrupted": 0, "canceled": 0}
}

// GetIdempotentJob returns the job previously created under the key, if any.
func (r *JobRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Job, error) {
	row := r.db.QueryRowContext(ctx, jobSelect+` WHERE idempotency_key = $1`, key)
	j, err := scanJob(row)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return j, err
}

func (r *JobRepo) GetJob(ctx context.Context, id string) (*Job, error) {
	row := r.db.QueryRowContext(ctx, jobSelect+` WHERE id = $1`, id)
	return scanJob(row)
}

// JobListFilter narrows job listings.
type JobListFilter struct {
	Type, State string
	PageSize    int
	Cursor      *Cursor
	Order       string
}

func (r *JobRepo) ListJobs(ctx context.Context, f JobListFilter) ([]*Job, *Cursor, error) {
	where, args := []string{"1=1"}, []any{}
	if f.Type != "" {
		args = append(args, f.Type)
		where = append(where, fmt.Sprintf("type = $%d", len(args)))
	}
	if f.State != "" {
		args = append(args, f.State)
		where = append(where, fmt.Sprintf("state = $%d", len(args)))
	}
	jobs, next, err := r.paginate(ctx, jobSelect, "jobs", where, args, f.PageSize, f.Cursor, f.Order)
	return jobs, next, err
}

// MachineIDs returns the target machines of a job in task creation order.
func (r *JobRepo) MachineIDs(ctx context.Context, jobID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT machine_id FROM tasks WHERE job_id = $1 ORDER BY created_at, id`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *JobRepo) GetTask(ctx context.Context, id string) (*Task, error) {
	row := r.db.QueryRowContext(ctx, taskSelect+` WHERE id = $1`, id)
	return scanTask(row)
}

// TaskListFilter narrows task listings.
type TaskListFilter struct {
	JobID    string
	State    string
	PageSize int
	Cursor   *Cursor
	Order    string
}

func (r *JobRepo) ListTasks(ctx context.Context, f TaskListFilter) ([]*Task, *Cursor, error) {
	where, args := []string{"job_id = $1"}, []any{f.JobID}
	if f.State != "" {
		args = append(args, f.State)
		where = append(where, fmt.Sprintf("state = $%d", len(args)))
	}
	tasks, next, err := r.paginateTasks(ctx, where, args, f.PageSize, f.Cursor, f.Order)
	return tasks, next, err
}

// Stages returns the stage rows of a task ordered by seq.
func (r *JobRepo) Stages(ctx context.Context, taskID string) ([]*Stage, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT task_id, seq, name, state, attempt, started_at, finished_at, duration_ms, noop
		FROM task_stages WHERE task_id = $1 ORDER BY seq`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Stage
	for rows.Next() {
		var s Stage
		var started, finished sql.NullTime
		var dur sql.NullInt64
		if err := rows.Scan(&s.TaskID, &s.Seq, &s.Name, &s.State, &s.Attempt,
			&started, &finished, &dur, &s.Noop); err != nil {
			return nil, err
		}
		if started.Valid {
			t := started.Time
			s.StartedAt = &t
		}
		if finished.Valid {
			t := finished.Time
			s.FinishedAt = &t
		}
		if dur.Valid {
			v := dur.Int64
			s.DurationMs = &v
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// ── task lifecycle: CAS transitions owned by the runner ────────────────────

// ClaimTask marks a queued message's task running by its owner. The CAS on
// state means: a task already reaped (interrupted) or canceled rejects the
// claim — the caller then Acks the stale message and moves on.
func (r *JobRepo) ClaimTask(ctx context.Context, taskID, runnerID string, visibility time.Duration) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET
		  state = 'running', owner_runner = $2, heartbeat_at = now(),
		  stage_deadline = now() + make_interval(secs => $3),
		  updated_at = now()
		WHERE id = $1 AND state = 'pending'`,
		taskID, runnerID, visibility.Seconds())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// StealInterruptedTask re-claims an interrupted task for its retry. Retry is
// an explicit API action; a late redelivery of the old queue message hits the
// state guard and does NOT revive the task.
func (r *JobRepo) StealInterruptedTask(ctx context.Context, taskID, runnerID string, visibility time.Duration) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET
		  state = 'running', owner_runner = $2, heartbeat_at = now(),
		  error = NULL, cancel_requested = false,
		  stage_deadline = now() + make_interval(secs => $3),
		  updated_at = now()
		WHERE id = $1 AND state = 'interrupted'`,
		taskID, runnerID, visibility.Seconds())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Heartbeat refreshes ownership (docs/08-data-model.md iron rule 3).
// Returns false when ownership was lost (reaped) — the runner must stop.
func (r *JobRepo) Heartbeat(ctx context.Context, taskID, runnerID string) (bool, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET heartbeat_at = now(), updated_at = now()
		WHERE id = $1 AND owner_runner = $2 AND state = 'running'`, taskID, runnerID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// IsCancelRequested reads the cooperative cancel flag.
func (r *JobRepo) IsCancelRequested(ctx context.Context, taskID string) (bool, error) {
	var v bool
	err := r.db.QueryRowContext(ctx,
		`SELECT cancel_requested FROM tasks WHERE id = $1`, taskID).Scan(&v)
	return v, err
}

// AdvanceStage marks stage seq done and moves the task to seq+1 (or leaves
// the task at the final stage for completion). CAS on stage_index prevents
// concurrent/late owners from skipping stages (docs/02-architecture.md §2.6).
func (r *JobRepo) AdvanceStage(ctx context.Context, taskID string, fromSeq int) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE task_stages SET state='succeeded', finished_at = now(),
		  duration_ms = (extract(epoch from (now() - started_at)) * 1000)::int
		WHERE task_id = $1 AND seq = $2 AND state <> 'succeeded'`, taskID, fromSeq)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		UPDATE tasks SET stage_index = $2, stage_attempt = 0, updated_at = now()
		WHERE id = $1 AND stage_index = $2 - 1`, taskID, fromSeq+1)
	return err
}

// StartStage marks the current stage running.
func (r *JobRepo) StartStage(ctx context.Context, taskID string, seq int) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE task_stages SET state='running', started_at = COALESCE(started_at, now()),
		  attempt = attempt + 1
		WHERE task_id = $1 AND seq = $2`, taskID, seq)
	return err
}

// MarkStageNoop flags the current stage as a pass-through (configure_raid with
// no hardware RAID declared): state advances via AdvanceStage as usual — the
// flag only records that nothing was there to do, so the console can render
// "skipped" instead of a millisecond duration. The spec snapshot is immutable
// per job, so a retry re-derives the same verdict; the flag is never cleared.
func (r *JobRepo) MarkStageNoop(ctx context.Context, taskID string, seq int) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE task_stages SET noop = true
		WHERE task_id = $1 AND seq = $2`, taskID, seq)
	return err
}

// FailStage marks the current stage failed.
func (r *JobRepo) FailStage(ctx context.Context, taskID string, seq int) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE task_stages SET state='failed', finished_at = now(),
		  duration_ms = (extract(epoch from (now() - started_at)) * 1000)::int
		WHERE task_id = $1 AND seq = $2`, taskID, seq)
	return err
}

// CompleteTask finishes a task successfully.
func (r *JobRepo) CompleteTask(ctx context.Context, taskID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='succeeded', stage_attempt = stage_attempt + 1,
		  finished_at = now(), updated_at = now(), error = NULL
		WHERE id = $1`, taskID)
	return err
}

// FailTask finishes a task with a classified error (terminal for this attempt
// chain: the retry ceiling was reached or the error is non-retryable).
func (r *JobRepo) FailTask(ctx context.Context, taskID string, errInfo ErrorInfo) error {
	b, _ := json.Marshal(errInfo)
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='failed', error = $2, finished_at = now(), updated_at = now()
		WHERE id = $1`, taskID, b)
	return err
}

// BumpAttempt records a retryable failure: the task goes back to pending for
// another delivery, attempt count carried in stage_attempt.
func (r *JobRepo) BumpAttempt(ctx context.Context, taskID string, errInfo ErrorInfo) error {
	b, _ := json.Marshal(errInfo)
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='pending', owner_runner = NULL, heartbeat_at = NULL,
		  stage_attempt = stage_attempt + 1, error = $2, updated_at = now()
		WHERE id = $1 AND state = 'running'`, taskID, b)
	return err
}

// MarkCanceled cancels a non-terminal task. The control plane uses it for
// pending/interrupted tasks (its one sanctioned write, docs/08-data-model.md
// iron rule 1); the runner uses it for running tasks it owns when it observes
// the cooperative cancel flag — same single-writer discipline, owner-driven.
func (r *JobRepo) MarkCanceled(ctx context.Context, taskID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='canceled', finished_at = now(), updated_at = now()
		WHERE id = $1 AND state IN ('pending', 'running', 'interrupted')`, taskID)
	return err
}

// RequestCancel flags a running task; the owner honors it at its next check
// and performs compensation.
func (r *JobRepo) RequestCancel(ctx context.Context, taskID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET cancel_requested = true, updated_at = now() WHERE id = $1`, taskID)
	return err
}

// InterruptTask is the reaper's single sanctioned write: heartbeat lost →
// interrupted, ownership released, retryable.
func (r *JobRepo) InterruptTask(ctx context.Context, taskID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='interrupted', owner_runner = NULL, updated_at = now()
		WHERE id = $1 AND state = 'running'`, taskID)
	return err
}

// InterruptStaleTasks reaps every running task whose heartbeat is older than
// the timeout and returns the reaped ids.
// InterruptStaleTasks reaps every running task whose heartbeat is older than
// the limit. Tasks carrying a cancel flag settle as canceled (their owner
// runner is gone — nobody will honor the flag cooperatively, and leaving
// them interrupted pins the job non-terminal forever; observed live when an
// engine upgrade restart killed both the runner and its heartbeats while a
// cancel was flagged). Others become retryable interrupted as before.
func (r *JobRepo) InterruptStaleTasks(ctx context.Context, olderThan time.Duration) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		UPDATE tasks SET
		  state = CASE WHEN cancel_requested THEN 'canceled' ELSE 'interrupted' END,
		  owner_runner = NULL, updated_at = now()
		WHERE state = 'running'
		  AND heartbeat_at IS NOT NULL
		  AND heartbeat_at < now() - make_interval(secs => $1)
		RETURNING id, state`, olderThan.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CancelPendingTasks cancels all non-terminal tasks of a job (control-plane
// cancel write) and flags running ones for cooperative cancel by their owner.
// Returns the flagged (still running) task ids.
func (r *JobRepo) CancelJobTasks(ctx context.Context, jobID string) ([]string, error) {
	if _, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET state='canceled', finished_at = now(), updated_at = now()
		WHERE job_id = $1 AND state IN ('pending', 'interrupted')`, jobID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
		UPDATE tasks SET cancel_requested = true, updated_at = now()
		WHERE job_id = $1 AND state = 'running' RETURNING id`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ── job aggregation ─────────────────────────────────────────────────────────

// RecomputeJob refreshes the materialized summary and derives the job state.
// Called by the runner on every terminal transition; single UPDATE, no read-
// modify-write races with itself (last writer wins with identical data).
func (r *JobRepo) RecomputeJob(ctx context.Context, jobID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var s struct{ Total, Pending, Running, Succeeded, Failed, Interrupted, Canceled int }
	err = tx.QueryRowContext(ctx, `
		SELECT count(*),
		  count(*) FILTER (WHERE state = 'pending'),
		  count(*) FILTER (WHERE state = 'running'),
		  count(*) FILTER (WHERE state = 'succeeded'),
		  count(*) FILTER (WHERE state = 'failed'),
		  count(*) FILTER (WHERE state = 'interrupted'),
		  count(*) FILTER (WHERE state = 'canceled')
		FROM tasks WHERE job_id = $1`, jobID).
		Scan(&s.Total, &s.Pending, &s.Running, &s.Succeeded, &s.Failed, &s.Interrupted, &s.Canceled)
	if err != nil {
		return err
	}

	state := "running"
	allSettled := s.Running == 0 && s.Pending == 0 && s.Interrupted == 0
	switch {
	case s.Total == 0:
		// Zero tasks: the job has nothing left to run. This shape arises
		// when the tasks vanished out-of-band (machine delete cascades
		// tasks.machine_id away) — the cancel handler recomputes exactly
		// then, and the pending==total branch below would read 0==0 and
		// re-pin the job to 'pending' forever: cancel could never settle
		// it (real-hardware: three zombie 排队中 jobs on the office-PC
		// engine). Settle instead.
		state = "canceled"
	case s.Pending == s.Total:
		state = "pending"
	case !allSettled:
		// Interrupted tasks are retryable, not terminal: the job stays
		// non-terminal while anything remains un-resolved.
		state = "running"
	default:
		switch {
		case s.Succeeded == s.Total:
			state = "succeeded"
		case s.Canceled > 0 && s.Failed == 0:
			state = "canceled"
		case s.Failed == s.Total:
			state = "failed"
		default:
			state = "partial"
		}
	}

	summary, _ := json.Marshal(map[string]int{
		"total": s.Total, "pending": s.Pending, "running": s.Running,
		"succeeded": s.Succeeded, "failed": s.Failed,
		"interrupted": s.Interrupted, "canceled": s.Canceled,
	})

	var finished any
	if allSettled {
		finished = time.Now()
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE jobs SET summary = $2, state = $3, finished_at = COALESCE($4, finished_at), updated_at = now()
		WHERE id = $1`, jobID, summary, state, finished)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ExpireIdempotencyKeys drops replay keys older than the window.
func (r *JobRepo) ExpireIdempotencyKeys(ctx context.Context, ttl time.Duration) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE jobs SET idempotency_key = NULL
		WHERE idempotency_key IS NOT NULL AND created_at < now() - make_interval(secs => $1)`,
		ttl.Seconds())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ── scan helpers ────────────────────────────────────────────────────────────

const jobSelect = `
	SELECT id, type, request, action, spec_resolved, policy, idempotency_key, state, summary, created_by, created_at, updated_at, finished_at
	FROM jobs`

const taskSelect = `
	SELECT id, job_id, machine_id, state, flow_name, stage_index, stage_attempt, delivery_count,
	       stage_deadline, heartbeat_at, owner_runner, context, cancel_requested, error, created_at, updated_at, finished_at
	FROM tasks`

type scanner interface{ Scan(dest ...any) error }

func scanJob(row scanner) (*Job, error) {
	var j Job
	var request, action, spec, policy, summary []byte
	var idem sql.NullString
	var finished sql.NullTime
	err := row.Scan(&j.ID, &j.Type, &request, &action, &spec, &policy, &idem,
		&j.State, &summary, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	j.Request = json.RawMessage(request)
	if len(action) > 0 {
		j.Action = json.RawMessage(action)
	}
	if len(spec) > 0 {
		j.SpecResolved = json.RawMessage(spec)
	}
	_ = json.Unmarshal(policy, &j.Policy)
	if idem.Valid {
		v := idem.String
		j.IdempotencyKey = &v
	}
	_ = json.Unmarshal(summary, &j.Summary)
	if finished.Valid {
		t := finished.Time
		j.FinishedAt = &t
	}
	return &j, nil
}

func scanTask(row scanner) (*Task, error) {
	var t Task
	var contextRaw, errRaw []byte
	var deadline, heartbeat, finished sql.NullTime
	var owner sql.NullString
	var cancel bool
	err := row.Scan(&t.ID, &t.JobID, &t.MachineID, &t.State, &t.FlowName, &t.StageIndex,
		&t.StageAttempt, &t.DeliveryCount, &deadline, &heartbeat, &owner, &contextRaw,
		&cancel, &errRaw, &t.CreatedAt, &t.UpdatedAt, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if deadline.Valid {
		v := deadline.Time
		t.StageDeadline = &v
	}
	if heartbeat.Valid {
		v := heartbeat.Time
		t.HeartbeatAt = &v
	}
	if owner.Valid {
		v := owner.String
		t.OwnerRunner = &v
	}
	t.Context = json.RawMessage(contextRaw)
	t.CancelRequested = cancel
	if len(errRaw) > 0 {
		var ei ErrorInfo
		if json.Unmarshal(errRaw, &ei) == nil {
			t.Error = &ei
		}
	}
	if finished.Valid {
		v := finished.Time
		t.FinishedAt = &v
	}
	return &t, nil
}

// paginate is the shared keyset pagination over (created_at, id).
func (r *JobRepo) paginate(ctx context.Context, selectSQL, table string, where []string, args []any, pageSize int, cursor *Cursor, order string) ([]*Job, *Cursor, error) {
	if cursor != nil {
		args = append(args, cursor.CreatedAt, cursor.ID)
		op := "<"
		if order == "asc" {
			op = ">"
		}
		where = append(where, fmt.Sprintf("(created_at, id) %s ($%d, $%d)", op, len(args)-1, len(args)))
	}
	if order != "asc" {
		order = "desc"
	}
	limit := pageSize
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, selectSQL+
		" WHERE "+strings.Join(where, " AND ")+
		" ORDER BY created_at "+order+", id "+order+
		fmt.Sprintf(" LIMIT $%d", len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var items []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, j)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		next = &Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}

func (r *JobRepo) paginateTasks(ctx context.Context, where []string, args []any, pageSize int, cursor *Cursor, order string) ([]*Task, *Cursor, error) {
	if cursor != nil {
		args = append(args, cursor.CreatedAt, cursor.ID)
		op := "<"
		if order == "asc" {
			op = ">"
		}
		where = append(where, fmt.Sprintf("(created_at, id) %s ($%d, $%d)", op, len(args)-1, len(args)))
	}
	if order != "asc" {
		order = "desc"
	}
	limit := pageSize
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, taskSelect+
		" WHERE "+strings.Join(where, " AND ")+
		" ORDER BY created_at "+order+", id "+order+
		fmt.Sprintf(" LIMIT $%d", len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var items []*Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		next = &Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}

// ResetForRetry re-arms a failed/interrupted task for another delivery: it
// goes back to pending with ownership cleared; the stage index is preserved
// so retry re-enters at the last stage (docs/02-architecture.md §2: 可重试).
func (r *JobRepo) ResetForRetry(ctx context.Context, taskID string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE tasks SET
		  state = 'pending', owner_runner = NULL, heartbeat_at = NULL,
		  cancel_requested = false, error = NULL, finished_at = NULL,
		  stage_attempt = 0, updated_at = now()
		WHERE id = $1 AND state IN ('failed', 'interrupted')`, taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

// PatchTaskContext merges keys into a task's context with the optimistic-lock
// discipline (docs/08-data-model.md: single UPDATE with WHERE stage_index=?;
// no read-modify-write full overwrite). Conflict → ErrConflict, the caller
// retries or treats the task as progressed.
func (r *JobRepo) PatchTaskContext(ctx context.Context, taskID string, expectStageIndex int, patch map[string]any) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var raw []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT context FROM tasks WHERE id = $1 FOR UPDATE`, taskID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var current map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &current); err != nil {
			return fmt.Errorf("context corrupt: %w", err)
		}
	}
	if current == nil {
		current = map[string]any{}
	}
	for k, v := range patch {
		current[k] = v
	}
	merged, err := json.Marshal(current)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE tasks SET context = $2, updated_at = now()
		WHERE id = $1 AND stage_index = $3`, taskID, merged, expectStageIndex)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return tx.Commit()
}

// GetTaskByToken resolves a machine-facing task token to its task (the
// unguessable token is the credential for the render endpoints).
func (r *JobRepo) GetTaskByToken(ctx context.Context, token string) (*Task, error) {
	row := r.db.QueryRowContext(ctx, taskSelect+`
		WHERE context->>'token' = $1`, token)
	return scanTask(row)
}

// AppendInstallRecord merges an install progress record into context.
func (r *JobRepo) AppendInstallRecord(ctx context.Context, taskID string, stageIndex int, rec map[string]any) error {
	return r.PatchTaskContext(ctx, taskID, stageIndex, map[string]any{"install": rec})
}

// RecordInstallProgress merges installer progress into the task context
// (boot timestamps, completion report) under a row lock — terminal facts are
// monotonic, so no stage CAS here (docs/06-install-pipeline.md §3, §4).
func (r *JobRepo) RecordInstallProgress(ctx context.Context, taskID string, rec map[string]any) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var raw []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT context FROM tasks WHERE id = $1 FOR UPDATE`, taskID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var current map[string]any
	_ = json.Unmarshal(raw, &current)
	install, _ := current["install"].(map[string]any)
	if install == nil {
		install = map[string]any{}
	}
	for k, v := range rec {
		install[k] = v
	}
	current["install"] = install
	merged, err := json.Marshal(current)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET context = $2, updated_at = now() WHERE id = $1`, taskID, merged); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordInstallApplied records the AGENT's phase-one report: the image was
// laid down and the machine is about to reboot into first boot. It releases
// the pipeline's "is the payload still needed" concern (install_os drops the
// PXE payload on this marker) WITHOUT completing the task — the terminal
// completion is the first-boot callback from Windows itself
// (docs/compat/distros.md §windows agent apply: 假绿修复, 2026-09-22).
func (r *JobRepo) RecordInstallApplied(ctx context.Context, taskID, detail string) error {
	now := time.Now().UTC()
	return r.RecordInstallProgress(ctx, taskID, map[string]any{
		"applied_at": now, "applied_detail": detail,
	})
}

// RecordInstallComplete records the installer's completion report
// (status ok|failed) under a row lock: monotonic terminal facts, no stage CAS.
func (r *JobRepo) RecordInstallComplete(ctx context.Context, taskID, status, detail string) error {
	now := time.Now().UTC()
	return r.RecordInstallProgress(ctx, taskID, map[string]any{
		"completed_at": now, "status": status, "detail": detail,
	})
}

// RecordRescueProgress merges rescue progress into the task context under
// the "rescue" key — the rescue flow's counterpart of RecordInstallProgress
// (same row-lock, monotonic facts shape).
func (r *JobRepo) RecordRescueProgress(ctx context.Context, taskID string, rec map[string]any) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var raw []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT context FROM tasks WHERE id = $1 FOR UPDATE`, taskID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var current map[string]any
	_ = json.Unmarshal(raw, &current)
	rescue, _ := current["rescue"].(map[string]any)
	if rescue == nil {
		rescue = map[string]any{}
	}
	for k, v := range rec {
		rescue[k] = v
	}
	current["rescue"] = rescue
	merged, err := json.Marshal(current)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET context = $2, updated_at = now() WHERE id = $1`, taskID, merged); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordRescueReady records the rescue agent's report (status ok|failed)
// under a row lock: monotonic terminal facts, no stage CAS. status ok means
// the in-memory rescue system is up (sshd + keys per the request); the
// rescue stage releases the boot payload on this marker and completes.
func (r *JobRepo) RecordRescueReady(ctx context.Context, taskID, status, detail string) error {
	now := time.Now().UTC()
	return r.RecordRescueProgress(ctx, taskID, map[string]any{
		"ready_at": now, "status": status, "detail": detail,
	})
}

// ActiveTaskRef is the minimal identity of an unfinished task — the busy
// gate's error detail (docs/04-install-spec.md §5: a machine with an
// unfinished install task must have that job explicitly canceled first)
// and the console's busy view (machines/{id}/current-tasks).
type ActiveTaskRef struct {
	ID        string
	JobID     string
	State     string
	FlowName  string
	Attempt   int
	CreatedAt time.Time
}

// ActiveBlockingTasksByMachines returns, per machine, its latest unfinished
// install, rescue or decommission task (pending / running / interrupted —
// an interrupted task is retryable and will run again). The three flows are
// mutually exclusive by machine: an install wipes disks, rescue owns the
// boot chain, decommission erases everything — and none may queue behind
// another (docs/07-bmc.md §6.5/§6.6 — submissions answer 409
// JOB_MACHINE_BUSY naming the blocker). Machines without one are absent
// from the map; every requested machine missing from the result is free.
func (r *JobRepo) ActiveBlockingTasksByMachines(ctx context.Context, machineIDs []string) (map[string]ActiveTaskRef, error) {
	out := make(map[string]ActiveTaskRef, len(machineIDs))
	if len(machineIDs) == 0 {
		return out, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT ON (machine_id) machine_id, id, job_id, state
		FROM tasks
		WHERE machine_id = ANY($1) AND flow_name IN ('install', 'rescue', 'decommission')
		  AND state IN ('pending', 'running', 'interrupted')
		ORDER BY machine_id, created_at DESC`, machineIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid string
		var ref ActiveTaskRef
		if err := rows.Scan(&mid, &ref.ID, &ref.JobID, &ref.State); err != nil {
			return nil, err
		}
		out[mid] = ref
	}
	return out, rows.Err()
}

// ActiveTasksByMachine returns every unfinished task (pending / running /
// interrupted) of one machine, oldest first. Unlike the busy gate — which
// only weighs install tasks — this is the full in-flight view: power and
// discover tasks may legitimately run alongside an install.
func (r *JobRepo) ActiveTasksByMachine(ctx context.Context, machineID string) ([]ActiveTaskRef, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, job_id, state, flow_name, stage_attempt, created_at
		FROM tasks
		WHERE machine_id = $1 AND state IN ('pending', 'running', 'interrupted')
		ORDER BY created_at, id`, machineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActiveTaskRef
	for rows.Next() {
		var ref ActiveTaskRef
		if err := rows.Scan(&ref.ID, &ref.JobID, &ref.State, &ref.FlowName, &ref.Attempt, &ref.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
