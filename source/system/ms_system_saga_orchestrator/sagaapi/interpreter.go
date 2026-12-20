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
	api         *API
	req         SagaRequest
	steps       []Step
	sagaID      string
	ctx         map[string]any
	snapshots   []map[string]any
	responses   []any
	deleted     [][]map[string]any
	failureKind string
	failedStep  string
	// failedAt — индекс упавшего шага (-1, пока падения не было).
	failedAt int
	// Неизвестный исход POST: сирота возможна, откат честно неполный,
	// пока компенсация упавшего шага по ключу саги не прошла успешно.
	rollbackIncomplete bool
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
		failedAt:  -1,
	}
}

// hasExplicitMapping сообщает, что шаг задаёт тело явным map/fields, а не
// копией всего контекста (та же развилка, что в buildBody).
func hasExplicitMapping(raw any) bool {
	switch raw.(type) {
	case []any, map[string]any:
		return true
	}
	return false
}

// shapeBody применяет правила саги к телу шага после buildBody:
//   - POST всегда несёт ключ саги в id_transaction (по нему приёмник
//     идемпотентен, а компенсация удаляет созданную строку);
//   - PUT, собранный копией всего контекста, не перезаписывает ключ строки
//     на id текущей саги — строка сохраняет ключ создания.
func shapeBody(body map[string]any, step Step, sagaID string) {
	switch step.Method {
	case "post":
		// POST всегда несёт ключ ТЕКУЩЕЙ саги. Не доверяем значению из map/ctx:
		// GET-FK или старые поля строки могли принести ключ прошлой операции,
		// тогда компенсация по ?id_transaction=<saga_id> не найдёт строку.
		body["id_transaction"] = sagaID
	case "put":
		if !hasExplicitMapping(step.Map) {
			delete(body, "id_transaction")
		}
	}
}

// markStep пишет статус шага в журнал и логирует сбой записи (не глотаем
// ошибку БД молча: иначе сага продолжает идти без достоверного журнала).
func (r *runner) markStep(sagaID string, stepNo int, status string, request, response, before any) {
	if err := r.api.markStep(sagaID, stepNo, status, request, response, before); err != nil {
		log.Printf("[saga] %s: mark step %d %s: %v", sagaID, stepNo, status, err)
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
			r.markStep(r.sagaID, step.stepNo(), stepSkipped, nil, nil, r.snapshots[i])
			continue
		}
		params, _, skip := buildQueryAndFilter(step, r.ctx)
		if skip {
			r.markStep(r.sagaID, step.stepNo(), stepSkipped, nil, nil, r.snapshots[i])
			continue
		}
		body := buildBody(step, r.ctx)
		shapeBody(body, step, r.sagaID)
		if step.Method == "post" && r.injectBasis(step) {
			addBasisToBody(body, r.ctx)
		}
		retries := 1
		if step.Method == "post" {
			retries = 0
		}
		requestLog := map[string]any{"body": body, "query": params}
		// Перед удалением снимаем ВСЕ удаляемые строки: DELETE отдаёт 204 без
		// тела, а компенсации надо их восстановить. Бэкенд по умолчанию отдаёт
		// 20 строк, поэтому snapshotRows ходит по страницам. Не смогли снять —
		// не удаляем: иначе откат молча объявит «всё отменено» при потере данных.
		if step.Method == "delete" {
			rows, snapErr := r.api.caller.snapshotRows(ctx, step.EndPoint, r.req.DocumentEndpoint, params)
			if snapErr != nil {
				fail := &stepError{
					Message: fmt.Sprintf("cannot snapshot rows of service %s before delete", step.EndPoint),
					Detail:  detailOf(snapErr),
					Kind:    kindOf(snapErr),
				}
				return r.failStep(ctx, i, step, requestLog, fail)
			}
			r.deleted[i] = rows
		}
		resp, err := r.api.caller.call(ctx, strings.ToUpper(step.Method), step.EndPoint, r.req.DocumentEndpoint, params, body, retries)
		if err != nil {
			return r.failStep(ctx, i, step, requestLog, err)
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
		// id_transaction — системный ключ текущей саги: GET-запись/старый FK
		// могли принести ключ прошлой операции, не даём ему «протухнуть».
		r.ctx["id_transaction"] = r.sagaID
		stepResponse := resp
		if step.Method == "delete" {
			stepResponse = map[string]any{"deleted": r.deleted[i]}
		}
		r.markStep(r.sagaID, step.stepNo(), stepDone, requestLog, stepResponse, r.snapshots[i])
	}
	if err := r.api.finishSaga(r.sagaID, sagaOutcome{
		Status: statusCompleted, Context: r.ctx,
	}); err != nil {
		log.Printf("[saga] %s: finish completed: %v", r.sagaID, err)
	}
	res, err := r.api.result(r.sagaID, r.ctx)
	if err != nil {
		log.Printf("[saga] %s: build result: %v", r.sagaID, err)
	}
	return res
}

// compensationPlanForFailure решает, какие шаги откатывать при падении шага
// failedAt. Обычно это failedAt-1 … 0. Исключение — POST с неизвестным
// исходом (сервис не ответил / таймаут): запись могла быть создана, поэтому
// пробуем компенсацию самого упавшего шага. Откат считается полным, только
// если эта компенсация реально прошла (см. compensateFrom); иначе сага
// честно уходит в failed + «incomplete rollback».
func compensationPlanForFailure(failedAt int, step Step, err error) ([]int, bool) {
	plan := buildCompensationPlan(failedAt)
	// Неизвестный исход бывает у любой изменяющей операции: PUT мог изменить,
	// DELETE мог удалить. GET побочных эффектов не имеет.
	unknown := step.Method != "get" && kindOf(err) == "unavailable"
	if unknown && step.Compensate != nil {
		plan = append([]int{failedAt}, plan...)
	}
	return plan, unknown
}

// rollbackOutcome решает финальный статус отката и текст ошибки.
// incomplete rollback громкий; неизвестный исход POST (rollbackIncomplete)
// прощается только если компенсация упавшего шага реально прошла.
func rollbackOutcome(complete, rollbackIncomplete, failedResolved bool, causeMsg string) (string, string) {
	if !complete || (rollbackIncomplete && !failedResolved) {
		return statusFailed, "incomplete rollback: " + causeMsg
	}
	return statusCompensated, causeMsg
}

// failStep журналирует падение и уводит сагу в компенсацию.
func (r *runner) failStep(ctx context.Context, i int, step Step, requestLog map[string]any, err error) SagaResult {
	r.failureKind = kindOf(err)
	r.failedStep = step.EndPoint
	r.failedAt = i
	resp := map[string]any{"error": detailOf(err)}
	if step.Method == "delete" && len(r.deleted[i]) > 0 {
		// Снимок удаляемых строк переживает падение и рестарт: иначе recovery
		// не сможет восстановить строки упавшего с неизвестным исходом DELETE.
		resp["deleted"] = r.deleted[i]
	}
	r.markStep(r.sagaID, step.stepNo(), stepFailed, requestLog, resp, r.snapshots[i])
	plan, incomplete := compensationPlanForFailure(i, step, err)
	r.rollbackIncomplete = incomplete
	return r.compensateFrom(ctx, plan, err)
}

func (r *runner) compensateFrom(ctx context.Context, plan []int, cause error) SagaResult {
	complete := true
	// rollbackIncomplete: неизвестный исход упавшего изменяющего шага или
	// шаг recovery, который мог что-то сделать без снимка. Перестаёт быть
	// «неполным» только после успешной компенсации конкретного failedAt.
	failedResolved := !r.rollbackIncomplete
	for _, i := range plan {
		step := r.steps[i]
		if step.Compensate == nil {
			if step.Method != "get" {
				complete = false
				log.Printf("[saga] %s: step %d has no compensate", r.sagaID, step.stepNo())
				r.markStep(r.sagaID, step.stepNo(), stepCompensationFailed, nil, nil, nil)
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
			var restoreErrs []string
			for _, row := range rows {
				if _, err := r.api.caller.call(ctx, http.MethodPost, cand.EndPoint, r.req.DocumentEndpoint, nil, row, 0); err != nil {
					restored = false
					restoreErrs = append(restoreErrs, detailOf(err))
					log.Printf("[saga] %s: step %d restore failed: %s", r.sagaID, step.stepNo(), detailOf(err))
				}
			}
			st := stepCompensated
			var resp any
			if !restored {
				st = stepCompensationFailed
				complete = false
				// Сохраняем и снимок, и причину: иначе по журналу не понять,
				// почему строки не вернулись (deleted + error, как у упавшего DELETE).
				resp = map[string]any{"deleted": rows, "error": strings.Join(restoreErrs, "; ")}
			} else if i == r.failedAt {
				// Упавший DELETE с неизвестным исходом успешно восстановлен
				// из снимка: откат этого шага доказан, «неполным» не считается.
				failedResolved = true
			}
			request := map[string]any{"restored": rows}
			if len(rows) == 0 {
				// Явно журналируем no-op: снимок пуст — удалять было нечего,
				// восстанавливать тоже нечего.
				request["note"] = "no rows to restore"
			}
			r.markStep(r.sagaID, step.stepNo(), st, request, resp, nil)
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
			// Шаг был выполнен, но компенсация не смогла найти цель (фильтр
			// не резолвится) — это НЕ успешный откат: честно помечаем
			// compensation_failed и делаем итог неполным.
			complete = false
			log.Printf("[saga] %s: step %d compensation filter resolved to nothing", r.sagaID, step.stepNo())
			r.markStep(r.sagaID, step.stepNo(), stepCompensationFailed,
				map[string]any{"reason": "compensation filter resolved to nothing"}, nil, nil)
			continue
		}
		body := buildBody(cStep, cctx)
		_, err := r.api.caller.call(ctx, strings.ToUpper(cStep.Method), cStep.EndPoint, r.req.DocumentEndpoint, params, body, 1)
		if err != nil {
			complete = false
			log.Printf("[saga] %s: step %d compensation failed: %s", r.sagaID, step.stepNo(), detailOf(err))
			r.markStep(r.sagaID, step.stepNo(), stepCompensationFailed,
				map[string]any{"body": body, "query": params}, map[string]any{"error": detailOf(err)}, nil)
			continue
		}
		r.markStep(r.sagaID, step.stepNo(), stepCompensated,
			map[string]any{"body": body, "query": params}, nil, nil)
		if i == r.failedAt {
			failedResolved = true
		}
	}

	status, msg := rollbackOutcome(complete, r.rollbackIncomplete, failedResolved, cause.Error())
	if err := r.api.finishSaga(r.sagaID, sagaOutcome{
		Status: status, ErrText: msg, FailureKind: r.failureKind, FailedStep: r.failedStep,
	}); err != nil {
		log.Printf("[saga] %s: finish %s: %v", r.sagaID, status, err)
	}
	res, err := r.api.result(r.sagaID, nil)
	if err != nil {
		log.Printf("[saga] %s: build result: %v", r.sagaID, err)
	}
	res.FailureKind = r.failureKind
	// Компенсация упавшего шага перезаписывает его статус в журнале,
	// но ответ должен называть реально упавший сервис.
	if r.failedStep != "" {
		res.FailedStep = r.failedStep
	}
	return res
}
