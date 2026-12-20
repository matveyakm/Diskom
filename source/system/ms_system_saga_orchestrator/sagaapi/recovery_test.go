package sagaapi

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

func TestApplyRecoverySteps(t *testing.T) {
	steps := []Step{
		{Step: 1, Method: "post", EndPoint: "a"},
		{Step: 2, Method: "post", EndPoint: "b"},
		{Step: 3, Method: "post", EndPoint: "c"},
		{Step: 4, Method: "post", EndPoint: "d", Compensate: &Step{Method: "delete", EndPoint: "d"}},
	}
	r := &runner{
		steps:     steps,
		snapshots: make([]map[string]any, len(steps)),
		responses: make([]any, len(steps)),
	}
	byNo := map[int]stepRow{
		1: {StepNo: 1, Status: stepDone, Before: map[string]any{"a": float64(1)}, Response: map[string]any{"id": float64(1)}},
		2: {StepNo: 2, Status: stepSkipped},
		3: {StepNo: 3, Status: stepCompensationFailed, Before: map[string]any{"b": float64(2)}},
		4: {StepNo: 4, Status: stepPending}, // POST с compensate: безопасно удалить по ключу
	}
	plan, incomplete := applyRecoverySteps(r, byNo)
	if want := []int{3, 2, 0}; !reflect.DeepEqual(plan, want) {
		t.Fatalf("plan = %v, want %v", plan, want)
	}
	if incomplete {
		t.Fatal("pending POST with compensate must not be incomplete")
	}
	if r.snapshots[0]["a"] != float64(1) || r.snapshots[2]["b"] != float64(2) {
		t.Fatalf("snapshots not restored: %#v", r.snapshots)
	}
	if rec := firstRecordOf(r.responses[0]); rec == nil || rec["id"] != float64(1) {
		t.Fatalf("response not restored: %#v", r.responses[0])
	}
}

func TestApplyRecoveryStepsFailedAndPendingPut(t *testing.T) {
	steps := []Step{
		{Step: 1, Method: "post", EndPoint: "a"},
		{Step: 2, Method: "put", EndPoint: "b"},
		{Step: 3, Method: "get", EndPoint: "c"},
		{Step: 4, Method: "post", EndPoint: "d"},
	}
	r := &runner{
		steps:     steps,
		snapshots: make([]map[string]any, len(steps)),
		responses: make([]any, len(steps)),
	}
	byNo := map[int]stepRow{
		1: {StepNo: 1, Status: stepDone},
		2: {StepNo: 2, Status: stepPending}, // PUT без снимка: мог примениться
		3: {StepNo: 3, Status: stepPending}, // GET — безвреден
		4: {StepNo: 4, Status: stepFailed},  // упавший POST — тоже в план
	}
	plan, incomplete := applyRecoverySteps(r, byNo)
	if want := []int{3, 0}; !reflect.DeepEqual(plan, want) {
		t.Fatalf("plan = %v, want %v", plan, want)
	}
	if !incomplete {
		t.Fatal("pending PUT without snapshot must mark rollback incomplete")
	}
	if got := recoveryFailedStep(steps, byNo, incomplete); got != "d" {
		t.Fatalf("failed step = %q, want d", got)
	}
}

func TestApplyRecoveryStepsEmpty(t *testing.T) {
	steps := []Step{
		{Step: 1, Method: "get", EndPoint: "a"},
		{Step: 2, Method: "post", EndPoint: "b"},
	}
	r := &runner{
		steps:     steps,
		snapshots: make([]map[string]any, len(steps)),
		responses: make([]any, len(steps)),
	}
	byNo := map[int]stepRow{
		1: {StepNo: 1, Status: stepPending},
		2: {StepNo: 2, Status: stepSkipped},
	}
	plan, incomplete := applyRecoverySteps(r, byNo)
	if len(plan) != 0 || incomplete {
		t.Fatalf("want empty plan and complete=false, got plan=%v incomplete=%v", plan, incomplete)
	}
}

func TestApplyRecoveryStepsMissingJournalRow(t *testing.T) {
	steps := []Step{{Step: 1, Method: "post", EndPoint: "a"}}
	r := &runner{
		steps:     steps,
		snapshots: make([]map[string]any, len(steps)),
		responses: make([]any, len(steps)),
	}
	plan, incomplete := applyRecoverySteps(r, map[int]stepRow{})
	if len(plan) != 0 || !incomplete {
		t.Fatalf("missing non-get row must be incomplete: plan=%v incomplete=%v", plan, incomplete)
	}
}

func TestSagaResultErrorStatus(t *testing.T) {
	if got := sagaResultErrorStatus(fmt.Errorf("%w: s1", errSagaNotFound)); got != http.StatusNotFound {
		t.Fatalf("not found: got %d, want 404", got)
	}
	if got := sagaResultErrorStatus(errors.New("db down")); got != http.StatusInternalServerError {
		t.Fatalf("db error: got %d, want 500", got)
	}
}
