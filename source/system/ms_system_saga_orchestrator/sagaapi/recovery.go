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
		_ = a.finishSaga(sagaID, statusFailed, "cannot decode saga payload on recovery")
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
	var plan []int
	for i, s := range r.steps {
		st, ok := byNo[s.stepNo()]
		if !ok {
			continue
		}
		r.snapshots[i] = st.Before
		r.responses[i] = st.Response
		if st.Status == stepDone || st.Status == stepCompensationFailed {
			plan = append(plan, i)
		}
	}
	for i, j := 0, len(plan)-1; i < j; i, j = i+1, j-1 {
		plan[i], plan[j] = plan[j], plan[i]
	}
	r.compensateFrom(context.Background(), plan,
		errors.New("orchestrator restarted with running saga"))
}
