package sagaapi

import (
	"encoding/json"
	"fmt"
	"time"
)

// Журнал саги. DDL — только dbshell/db.sh (правило P-07, без AutoMigrate).
// jsonb-колонки читаем как text и пишем через ?::jsonb: так не нужен
// gorm.io/datatypes, а GORM сканирует в обычные string.

type sagaRow struct {
	SagaID    string `gorm:"column:saga_id"`
	Kind      string `gorm:"column:kind"`
	Status    string `gorm:"column:status"`
	Payload   string `gorm:"column:payload"`
	Error     string `gorm:"column:error"`
	ClaimedAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

type stepRow struct {
	StepNo     int
	EndPoint   string
	Method     string
	Request    map[string]any
	Response   map[string]any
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

// beginSaga создаёт сагу и все её шаги. Повтор по saga_id не исполняется:
// UNIQUE (saga_id) + ON CONFLICT DO NOTHING дают идемпотентность.
func (a *API) beginSaga(req SagaRequest, sagaID string) (bool, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	res := a.db.Exec(`
		INSERT INTO saga (saga_id, kind, status, payload)
		VALUES (?, ?, ?, ?::jsonb)
		ON CONFLICT (saga_id) DO NOTHING`,
		sagaID, req.Kind, statusRunning, string(payload))
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	for _, s := range sortSteps(req.Steps) {
		comp := "null"
		if s.Compensate != nil {
			b, err := json.Marshal(s.Compensate)
			if err != nil {
				return true, err
			}
			comp = string(b)
		}
		if err := a.db.Exec(`
			INSERT INTO saga_step (saga_id, step_no, end_point, method, compensate, status)
			VALUES (?, ?, ?, ?, ?::jsonb, ?)`,
			sagaID, s.stepNo(), s.EndPoint, s.Method, comp, stepPending).Error; err != nil {
			return true, err
		}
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

func (a *API) finishSaga(sagaID, status, errText string) error {
	return a.db.Exec(`
		UPDATE saga SET status = ?, error = ?, claimed_at = NULL, updated_at = now()
		WHERE saga_id = ?`, status, errText, sagaID).Error
}

func (a *API) loadSaga(sagaID string) (*sagaRow, error) {
	var rows []sagaRow
	err := a.db.Raw(`
		SELECT saga_id, kind, status, payload::text AS payload, error,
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
		_ = json.Unmarshal([]byte(r.Response), &s.Response)
		_ = json.Unmarshal([]byte(r.Before), &s.Before)
		if r.Compensate != "" && r.Compensate != "null" {
			_ = json.Unmarshal([]byte(r.Compensate), &s.Compensate)
		}
		out = append(out, s)
	}
	return out, nil
}

func (a *API) result(sagaID string, ctx map[string]any) (SagaResult, error) {
	row, err := a.loadSaga(sagaID)
	if err != nil {
		return SagaResult{}, err
	}
	if row == nil {
		return SagaResult{}, fmt.Errorf("saga %s not found", sagaID)
	}
	steps, err := a.loadSteps(sagaID)
	if err != nil {
		return SagaResult{}, err
	}
	out := SagaResult{
		SagaID: row.SagaID, Kind: row.Kind, Status: row.Status,
		Error: row.Error, Context: ctx, Steps: make([]StepResult, 0, len(steps)),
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
