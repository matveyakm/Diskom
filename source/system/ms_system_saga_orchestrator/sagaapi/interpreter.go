package sagaapi

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// resolveValue — перенос одноимённой функции из actionPipeline/index.ts.
// Отсутствующий ключ в контексте → буквальная строка-имя (главная мина:
// строка в int-колонку даёт 400 от Go-декодера).
func resolveValue(src any, ctx map[string]any) any {
	switch v := src.(type) {
	case string:
		if val, ok := ctx[v]; ok {
			if val == nil {
				return nil
			}
			return val
		}
		return v
	case map[string]any:
		if parts, ok := v["CONCAT"].([]any); ok {
			var b strings.Builder
			for _, p := range parts {
				if s, ok := p.(string); ok {
					if val, ok := ctx[s]; ok {
						if val != nil {
							b.WriteString(fmt.Sprint(val))
						}
						continue
					}
					b.WriteString(s)
					continue
				}
				if p != nil {
					b.WriteString(fmt.Sprint(p))
				}
			}
			return b.String()
		}
	}
	return src
}

func checkConditions(conds []map[string]any, ctx map[string]any) bool {
	for _, cond := range conds {
		for key, expected := range cond {
			got, ok := ctx[key]
			if !ok {
				got = nil
			}
			if fmt.Sprint(got) != fmt.Sprint(expected) {
				return false
			}
		}
	}
	return true
}

// firstRecordOf достаёт первую запись из ответа: одиночная строка как есть,
// пачка {data: [...]} — нулевой элемент, пустая пачка — nil.
func firstRecordOf(resp any) map[string]any {
	if m, ok := resp.(map[string]any); ok {
		if d, exists := m["data"]; exists {
			switch v := d.(type) {
			case []any:
				if len(v) > 0 {
					if rec, ok := v[0].(map[string]any); ok {
						return rec
					}
				}
				return nil
			case map[string]any:
				if inner, ok := v["data"].([]any); ok && len(inner) > 0 {
					if rec, ok := inner[0].(map[string]any); ok {
						return rec
					}
				}
				return v
			}
		}
		return m
	}
	if arr, ok := resp.([]any); ok && len(arr) > 0 {
		if rec, ok := arr[0].(map[string]any); ok {
			return rec
		}
	}
	return nil
}

func cloneMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func eachMapping(raw any) map[string]any {
	out := map[string]any{}
	switch m := raw.(type) {
	case []any:
		for _, item := range m {
			if mm, ok := item.(map[string]any); ok {
				for k, v := range mm {
					out[k] = v
				}
			}
		}
	case map[string]any:
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func buildBody(step Step, ctx map[string]any) map[string]any {
	body := map[string]any{}
	switch step.Map.(type) {
	case []any, map[string]any:
		for target, source := range eachMapping(step.Map) {
			body[target] = resolveValue(source, ctx)
		}
	default:
		for k, v := range ctx {
			body[k] = v
		}
	}
	switch step.Fields.(type) {
	case []any, map[string]any:
		for k, v := range eachMapping(step.Fields) {
			body[k] = v // литералы, движок их не резолвит
		}
	}
	return body
}

// isPresent — «нулевой FK = отсутствие связи» из MEMORY.md.
func isPresent(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case string:
		return x != "" && x != "0"
	case float64:
		return x != 0
	case bool:
		return true
	}
	return true
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// addBasisToBody — пара основания добавляется только в POST создания своего
// документа, когда она реально есть в контексте (не через resolveValue).
func addBasisToBody(body, ctx map[string]any) {
	id, ok := toFloat(ctx["id_basis"])
	if !ok || id <= 0 {
		return
	}
	endpoint, _ := ctx["endpoint_basis"].(string)
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return
	}
	body["id_basis"] = id
	body["endpoint_basis"] = endpoint
}

func applyDefaults(item, ctx map[string]any, fields []FormField) map[string]any {
	out := cloneMap(item)
	for _, f := range fields {
		if f.Default == nil || f.Readonly {
			continue
		}
		cur, exists := out[f.Field]
		if exists && cur != nil && cur != "" {
			continue
		}
		switch def := f.Default.(type) {
		case string:
			if def == "now()" {
				out[f.Field] = time.Now().UTC().Format("2006-01-02T15:04")
			} else {
				v := ctx[def]
				if v == nil {
					out[f.Field] = nil
				} else {
					out[f.Field] = v
				}
			}
		default:
			out[f.Field] = def
		}
	}
	return out
}

// buildQueryAndFilter собирает query шага и решает, является ли шаг
// молчаливым no-op (filter задан, но ни во что не резолвился).
func buildQueryAndFilter(step Step, ctx map[string]any) (url.Values, int, bool) {
	params := url.Values{}
	filterParams := 0
	hasFilterSpec := false

	switch f := step.Filter.(type) {
	case string:
		if f != "" {
			hasFilterSpec = true
			if v := ctx[f]; isPresent(v) {
				params.Set(f, fmt.Sprint(v))
				filterParams++
			}
		}
	case map[string]any:
		if len(f) > 0 {
			hasFilterSpec = true
			for target, source := range f {
				if s, ok := source.(string); ok {
					v, ok := ctx[s]
					if !ok || !isPresent(v) {
						continue
					}
					params.Set(target, fmt.Sprint(v))
					filterParams++
				} else if source != nil {
					params.Set(target, fmt.Sprint(source))
					filterParams++
				}
			}
		}
	}

	if hasFilterSpec && filterParams == 0 && step.Method != "post" {
		return params, filterParams, true
	}
	for target, value := range step.Query {
		if value == nil || value == "" {
			continue
		}
		params.Set(target, fmt.Sprint(value))
	}
	if step.Method == "delete" && step.Map != nil {
		for target, source := range eachMapping(step.Map) {
			if s, ok := source.(string); ok {
				v, ok := ctx[s]
				if !ok || !isPresent(v) {
					continue
				}
				params.Set(target, fmt.Sprint(v))
			} else if source != nil {
				params.Set(target, fmt.Sprint(source))
			}
		}
	}
	return params, filterParams, false
}

// buildCompensationPlan — порядок отката: от шага перед упавшим к первому.
func buildCompensationPlan(failedAt int) []int {
	out := make([]int, 0, failedAt)
	for i := failedAt - 1; i >= 0; i-- {
		out = append(out, i)
	}
	return out
}

func sortSteps(steps []Step) []Step {
	out := append([]Step(nil), steps...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].stepNo() < out[j].stepNo() })
	return out
}

type runner struct {
	api       *API
	req       SagaRequest
	steps     []Step
	sagaID    string
	ctx       map[string]any
	snapshots []map[string]any
	responses []any
	deleted   [][]map[string]any
}

func newRunner(api *API, req SagaRequest, sagaID string) *runner {
	steps := sortSteps(req.Steps)
	return &runner{
		api:       api,
		req:       req,
		steps:     steps,
		sagaID:    sagaID,
		snapshots: make([]map[string]any, len(steps)),
		responses: make([]any, len(steps)),
		deleted:   make([][]map[string]any, len(steps)),
	}
}

func (r *runner) injectBasis(step Step) bool {
	return (r.req.Kind == "onSaveNew" || r.req.Kind == "on_save_new") &&
		r.req.DocumentEndpoint != "" && step.EndPoint == r.req.DocumentEndpoint
}

func (r *runner) run(ctx context.Context) SagaResult {
	r.ctx = map[string]any{}
	for k, v := range r.req.Payload {
		r.ctx[k] = v
	}
	r.ctx["id_transaction"] = r.sagaID
	r.ctx["id_system_object"] = r.req.SystemObjectID
	r.ctx = applyDefaults(r.ctx, r.ctx, r.req.Fields)

	for i, step := range r.steps {
		r.snapshots[i] = cloneMap(r.ctx)
		if !checkConditions(step.Conditions, r.ctx) {
			_ = r.api.markStep(r.sagaID, step.stepNo(), stepSkipped, nil, nil, r.snapshots[i])
			continue
		}
		params, _, skip := buildQueryAndFilter(step, r.ctx)
		if skip {
			_ = r.api.markStep(r.sagaID, step.stepNo(), stepSkipped, nil, nil, r.snapshots[i])
			continue
		}
		body := buildBody(step, r.ctx)
		if step.Method == "post" && r.injectBasis(step) {
			addBasisToBody(body, r.ctx)
		}
		retries := 2
		if step.Method == "post" {
			retries = 0
		}
		// Перед удалением снимаем удаляемые строки: DELETE отдаёт 204 без тела,
		// а компенсации надо их восстановить. Снимок уезжает в журнал шага.
		if step.Method == "delete" {
			if snap, snapErr := r.api.caller.call(ctx, http.MethodGet, step.EndPoint, r.req.DocumentEndpoint, params, nil, 2); snapErr == nil {
				r.deleted[i] = extractRows(snap)
			}
		}
		requestLog := map[string]any{"body": body, "query": params}
		resp, err := r.api.caller.call(ctx, strings.ToUpper(step.Method), step.EndPoint, r.req.DocumentEndpoint, params, body, retries)
		if err != nil {
			_ = r.api.markStep(r.sagaID, step.stepNo(), stepFailed, requestLog,
				map[string]any{"error": err.Error()}, r.snapshots[i])
			return r.compensate(ctx, i, err)
		}
		r.responses[i] = resp
		record := firstRecordOf(resp)
		if step.Method == "get" && (step.Merge == nil || *step.Merge) && record != nil {
			for k, v := range record {
				r.ctx[k] = v
			}
		}
		for _, fk := range step.FK {
			if record == nil {
				break
			}
			for ctxField, respField := range fk {
				if v, ok := record[respField]; ok {
					r.ctx[ctxField] = v
				}
			}
		}
		r.ctx = applyDefaults(r.ctx, r.ctx, r.req.Fields)
		stepResponse := resp
		if step.Method == "delete" {
			stepResponse = map[string]any{"deleted": r.deleted[i]}
		}
		_ = r.api.markStep(r.sagaID, step.stepNo(), stepDone, requestLog, stepResponse, r.snapshots[i])
	}
	_ = r.api.finishSaga(r.sagaID, statusCompleted, "")
	res, err := r.api.result(r.sagaID, r.ctx)
	if err != nil {
		log.Printf("[saga] %s: build result: %v", r.sagaID, err)
	}
	return res
}

// compensate откатывает уже выполненные шаги в обратном порядке.
func (r *runner) compensate(ctx context.Context, failedAt int, cause error) SagaResult {
	return r.compensateFrom(ctx, buildCompensationPlan(failedAt), cause)
}

func (r *runner) compensateFrom(ctx context.Context, plan []int, cause error) SagaResult {
	complete := true
	for _, i := range plan {
		step := r.steps[i]
		if step.Compensate == nil {
			if step.Method != "get" {
				complete = false
				log.Printf("[saga] %s: step %d has no compensate", r.sagaID, step.stepNo())
				_ = r.api.markStep(r.sagaID, step.stepNo(), stepCompensationFailed, nil, nil, nil)
			}
			continue
		}
		cand := *step.Compensate
		if step.Method == "delete" && cand.Method == "post" && cand.Map == nil {
			rows := r.deleted[i]
			if len(rows) == 0 {
				rows = restoredRows(r.responses[i])
			}
			restored := true
			for _, row := range rows {
				if _, err := r.api.caller.call(ctx, http.MethodPost, cand.EndPoint, r.req.DocumentEndpoint, nil, row, 0); err != nil {
					restored = false
					log.Printf("[saga] %s: step %d restore failed: %v", r.sagaID, step.stepNo(), err)
				}
			}
			st := stepCompensated
			if !restored {
				st = stepCompensationFailed
				complete = false
			}
			_ = r.api.markStep(r.sagaID, step.stepNo(), st, map[string]any{"restored": rows}, nil, nil)
			continue
		}
		cctx := cloneMap(r.snapshots[i])
		if rec := firstRecordOf(r.responses[i]); rec != nil {
			for k, v := range rec {
				if _, exists := cctx[k]; !exists {
					cctx[k] = v
				}
			}
		}
		cctx["id_transaction"] = r.sagaID
		cStep := *step.Compensate
		params, _, skip := buildQueryAndFilter(cStep, cctx)
		if skip {
			continue
		}
		body := buildBody(cStep, cctx)
		_, err := r.api.caller.call(ctx, strings.ToUpper(cStep.Method), cStep.EndPoint, r.req.DocumentEndpoint, params, body, 2)
		if err != nil {
			complete = false
			log.Printf("[saga] %s: step %d compensation failed: %v", r.sagaID, step.stepNo(), err)
			_ = r.api.markStep(r.sagaID, step.stepNo(), stepCompensationFailed,
				map[string]any{"body": body, "query": params}, map[string]any{"error": err.Error()}, nil)
			continue
		}
		_ = r.api.markStep(r.sagaID, step.stepNo(), stepCompensated,
			map[string]any{"body": body, "query": params}, nil, nil)
	}

	status := statusCompensated
	msg := cause.Error()
	if !complete {
		status = statusFailed
		msg = "incomplete rollback: " + msg
	}
	_ = r.api.finishSaga(r.sagaID, status, msg)
	res, err := r.api.result(r.sagaID, nil)
	if err != nil {
		log.Printf("[saga] %s: build result: %v", r.sagaID, err)
	}
	return res
}
