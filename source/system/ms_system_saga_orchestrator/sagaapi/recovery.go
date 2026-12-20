package sagaapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"
)

// StartRecovery — best-effort: саги, оставшиеся running после рестарта
// оркестратора, компенсируются, а не висят в журнале вечно. Продолжать
// цепочку с середины нельзя без её контекста, который жил в памяти.
func (a *API) StartRecovery() {
	go func() {
		time.Sleep(5 * time.Second)
		ids, err := a.claimRunning(10)
		if err != nil {
			log.Printf("[saga-recovery] claim: %v", err)
			return
		}
		for _, id := range ids {
			a.recoverOne(id)
		}
		if len(ids) > 0 {
			log.Printf("[saga-recovery] recovered=%d", len(ids))
		}
	}()
}

func (a *API) recoverOne(sagaID string) {
	row, err := a.loadSaga(sagaID)
	if err != nil || row == nil || row.Status != statusRunning {
		return
	}
	var req SagaRequest
	if err := json.Unmarshal([]byte(row.Payload), &req); err != nil {
		log.Printf("[saga-recovery] %s: decode payload: %v", sagaID, err)
		if ferr := a.finishSaga(sagaID, sagaOutcome{
			Status: statusFailed, ErrText: "cannot decode saga payload on recovery",
			FailureKind: failureKindRecovery,
		}); ferr != nil {
			log.Printf("[saga-recovery] %s: finish failed: %v", sagaID, ferr)
		}
		return
	}
	stored, err := a.loadSteps(sagaID)
	if err != nil {
		log.Printf("[saga-recovery] %s: load steps: %v", sagaID, err)
		return
	}
	byNo := make(map[int]stepRow, len(stored))
	for _, s := range stored {
		byNo[s.StepNo] = s
	}

	r := newRunner(a, req, sagaID)
	plan, incomplete := applyRecoverySteps(r, byNo)
	if len(plan) == 0 && !incomplete {
		// Журнал цел, но выполненных шагов нет: компенсировать нечего, и
		// объявлять compensated (успешный откат) было бы ложью.
		if ferr := a.finishSaga(sagaID, sagaOutcome{
			Status: statusFailed, ErrText: "recovery: no completed steps to compensate",
			FailureKind: failureKindRecovery,
		}); ferr != nil {
			log.Printf("[saga-recovery] %s: finish failed: %v", sagaID, ferr)
		}
		return
	}
	r.rollbackIncomplete = incomplete
	r.failureKind = failureKindRecovery
	r.failedStep = recoveryFailedStep(r.steps, byNo, incomplete)
	r.compensateFrom(context.Background(), plan,
		errors.New("orchestrator restarted with running saga"))
}

// recoveryFailedStep называет сервис для алерта: сначала реально упавший шаг
// из журнала, затем (если откат неполный) незавершённый изменяющий шаг.
func recoveryFailedStep(steps []Step, byNo map[int]stepRow, incomplete bool) string {
	for _, s := range steps {
		if st, ok := byNo[s.stepNo()]; ok && st.Status == stepFailed {
			return s.EndPoint
		}
	}
	if incomplete {
		for _, s := range steps {
			if st, ok := byNo[s.stepNo()]; ok && st.Status == stepPending && s.Method != "get" {
				return s.EndPoint
			}
		}
	}
	return ""
}

// applyRecoverySteps восстанавливает снимки/ответы шагов из журнала и решает,
// что компенсировать (в порядке отката — от последнего шага к первому).
// Второй результат — откат заведомо неполный: был шаг, который мог изменить
// данные, но его нельзя безопасно откатить (pending PUT/DELETE без снимка,
// отсутствующая строка журнала). Чистая функция — таблично тестируется.
func applyRecoverySteps(r *runner, byNo map[int]stepRow) ([]int, bool) {
	var plan []int
	incomplete := false
	for i, s := range r.steps {
		st, ok := byNo[s.stepNo()]
		if !ok {
			if s.Method != "get" {
				incomplete = true
			}
			continue
		}
		r.snapshots[i] = st.Before
		r.responses[i] = st.Response
		switch st.Status {
		case stepDone, stepFailed, stepCompensationFailed:
			plan = append(plan, i)
		case stepPending:
			if s.Method == "post" && s.Compensate != nil {
				// POST мог не дойти или дойти; удаление по id_transaction
				// безопасно в обоих случаях (0 строк — тоже 204).
				plan = append(plan, i)
			} else if s.Method != "get" {
				// PUT/DELETE без сохранённого снимка: неизвестно, применилось ли.
				incomplete = true
			}
		}
	}
	for i, j := 0, len(plan)-1; i < j; i, j = i+1, j-1 {
		plan[i], plan[j] = plan[j], plan[i]
	}
	return plan, incomplete
}
