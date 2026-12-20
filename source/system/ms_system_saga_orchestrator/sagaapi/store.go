package sagaapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// errSagaNotFound отличает «саги нет» (404) от сбоя БД (500) в GET /api/saga.
var errSagaNotFound = errors.New("saga not found")

// Журнал саги. DDL — только dbshell/db.sh (правило P-07, без AutoMigrate).
// jsonb-колонки читаем как text и пишем через ?::jsonb: так не нужен
// gorm.io/datatypes, а GORM сканирует в обычные string.

type sagaRow struct {
	SagaID      string `gorm:"column:saga_id"`
	Kind        string `gorm:"column:kind"`
	Status      string `gorm:"column:status"`
	Payload     string `gorm:"column:payload"`
	Error       string `gorm:"column:error"`
	FailureKind string `gorm:"column:failure_kind"`
	FailedStep  string `gorm:"column:failed_step"`
	Context     string `gorm:"column:context"`
	ClaimedAt   *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type stepRow struct {
	StepNo     int
	EndPoint   string
	Method     string
	Request    map[string]any
	Response   any
	Before     map[string]any
	Compensate *Step
	Status     string
	Attempts   int
}

func jsonArg(v any) any {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return string(b)
}

// beginSaga создаёт сагу и все её шаги в одной транзакции. Повтор по saga_id
// не исполняется: UNIQUE (saga_id) + ON CONFLICT DO NOTHING дают идемпотентность.
// Ошибка на любом шаге откатывает всё: полупустого журнала не бывает.
func (a *API) beginSaga(req SagaRequest, sagaID string) (bool, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	steps := sortSteps(req.Steps)
	compensates := make([]string, len(steps))
	for i, s := range steps {
		compensates[i] = "null"
		if s.Compensate != nil {
			b, err := json.Marshal(s.Compensate)
			if err != nil {
				return false, err
			}
			compensates[i] = string(b)
		}
	}

	tx := a.db.Begin()
	if tx.Error != nil {
		return false, tx.Error
	}
	res := tx.Exec(`
		INSERT INTO saga (saga_id, kind, status, payload)
		VALUES (?, ?, ?, ?::jsonb)
		ON CONFLICT (saga_id) DO NOTHING`,
		sagaID, req.Kind, statusRunning, string(payload))
	if res.Error != nil {
		tx.Rollback()
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		tx.Rollback()
		return false, nil
	}
	for i, s := range steps {
		if err := tx.Exec(`
			INSERT INTO saga_step (saga_id, step_no, end_point, method, compensate, status)
			VALUES (?, ?, ?, ?, ?::jsonb, ?)`,
			sagaID, s.stepNo(), s.EndPoint, s.Method, compensates[i], stepPending).Error; err != nil {
			tx.Rollback()
			return false, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return false, err
	}
	return true, nil
}

func (a *API) markStep(sagaID string, stepNo int, status string, request, response, before any) error {
	return a.db.Exec(`
		UPDATE saga_step
		SET status = ?, attempts = attempts + 1,
		    request   = COALESCE(?::jsonb, request),
		    response  = COALESCE(?::jsonb, response),
		    before    = COALESCE(?::jsonb, before)
		WHERE saga_id = ? AND step_no = ?`,
		status, jsonArg(request), jsonArg(response), jsonArg(before), sagaID, stepNo).Error
}

// sagaOutcome — то, что фиксируется в строке saga при завершении саги:
// терминальный статус, причина, классификация сбоя, упавший сервис и
// финальный контекст (для повторного POST и GET с тем же saga_id).
type sagaOutcome struct {
	Status      string
	ErrText     string
	FailureKind string
	FailedStep  string
	Context     map[string]any
}

func (a *API) finishSaga(sagaID string, o sagaOutcome) error {
	return a.db.Exec(`
		UPDATE saga
		SET status = ?, error = ?, failure_kind = ?, failed_step = ?,
		    context = COALESCE(?::jsonb, '{}'::jsonb), claimed_at = NULL, updated_at = now()
		WHERE saga_id = ?`,
		o.Status, o.ErrText, o.FailureKind, o.FailedStep, jsonArg(o.Context), sagaID).Error
}

func decodeSagaContext(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m) == 0 {
		return nil
	}
	return m
}

func (a *API) loadSaga(sagaID string) (*sagaRow, error) {
	var rows []sagaRow
	err := a.db.Raw(`
		SELECT saga_id, kind, status, payload::text AS payload, error,
		       COALESCE(failure_kind, '') AS failure_kind,
		       COALESCE(failed_step, '') AS failed_step,
		       context::text AS context,
		       claimed_at, created_at, updated_at
		FROM saga WHERE saga_id = ?`, sagaID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (a *API) loadSteps(sagaID string) ([]stepRow, error) {
	var raw []struct {
		StepNo     int    `gorm:"column:step_no"`
		EndPoint   string `gorm:"column:end_point"`
		Method     string `gorm:"column:method"`
		Request    string `gorm:"column:request"`
		Response   string `gorm:"column:response"`
		Before     string `gorm:"column:before"`
		Compensate string `gorm:"column:compensate"`
		Status     string `gorm:"column:status"`
		Attempts   int    `gorm:"column:attempts"`
	}
	err := a.db.Raw(`
		SELECT step_no, end_point, method, request::text, response::text, before::text,
		       COALESCE(compensate::text, '') AS compensate, status, attempts
		FROM saga_step WHERE saga_id = ? ORDER BY step_no`, sagaID).Scan(&raw).Error
	if err != nil {
		return nil, err
	}
	out := make([]stepRow, 0, len(raw))
	for _, r := range raw {
		s := stepRow{
			StepNo: r.StepNo, EndPoint: r.EndPoint, Method: r.Method,
			Status: r.Status, Attempts: r.Attempts,
		}
		_ = json.Unmarshal([]byte(r.Request), &s.Request)
		if r.Response != "" && r.Response != "null" {
			_ = json.Unmarshal([]byte(r.Response), &s.Response)
		}
		_ = json.Unmarshal([]byte(r.Before), &s.Before)
		if r.Compensate != "" && r.Compensate != "null" {
			_ = json.Unmarshal([]byte(r.Compensate), &s.Compensate)
		}
		out = append(out, s)
	}
	return out, nil
}

// pickFailedStep называет шаг, который реально упал: алерт показывает именно
// его. compensation_failed — запасной вариант для recovery, где явного
// failed-шага в журнале может не быть.
func pickFailedStep(steps []stepRow) string {
	fallback := ""
	for _, s := range steps {
		if s.Status == stepFailed {
			return s.EndPoint
		}
		if s.Status == stepCompensationFailed && fallback == "" {
			fallback = s.EndPoint
		}
	}
	return fallback
}

func (a *API) result(sagaID string, ctx map[string]any) (SagaResult, error) {
	row, err := a.loadSaga(sagaID)
	if err != nil {
		return SagaResult{}, err
	}
	if row == nil {
		return SagaResult{}, fmt.Errorf("%w: %s", errSagaNotFound, sagaID)
	}
	steps, err := a.loadSteps(sagaID)
	if err != nil {
		return SagaResult{}, err
	}
	if ctx == nil {
		// Повторный POST/GET: отдаём сохранённый финальный контекст, а не пустоту.
		ctx = decodeSagaContext(row.Context)
	}
	failedStep := row.FailedStep
	if failedStep == "" {
		failedStep = pickFailedStep(steps)
	}
	out := SagaResult{
		SagaID: row.SagaID, Kind: row.Kind, Status: row.Status,
		Error: row.Error, FailureKind: row.FailureKind,
		Context: ctx, Steps: make([]StepResult, 0, len(steps)),
		FailedStep: failedStep,
	}
	for _, s := range steps {
		out.Steps = append(out.Steps, StepResult{
			StepNo: s.StepNo, Status: s.Status, Response: s.Response,
		})
	}
	return out, nil
}

// claimRunning забирает зависшие саги с арендой, чтобы два инстанса
// оркестратора не компенсировали одно и то же.
func (a *API) claimRunning(limit int) ([]string, error) {
	var rows []struct {
		SagaID string `gorm:"column:saga_id"`
	}
	err := a.db.Raw(`
		UPDATE saga SET claimed_at = now()
		WHERE saga_id IN (
			SELECT saga_id FROM saga
			WHERE status = ? AND (claimed_at IS NULL OR claimed_at < now() - interval '2 minutes')
			ORDER BY created_at LIMIT ?
			FOR UPDATE SKIP LOCKED
		) RETURNING saga_id`, statusRunning, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.SagaID)
	}
	return ids, nil
}
