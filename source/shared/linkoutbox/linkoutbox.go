// Package linkoutbox — transactional outbox для доставки прямых связей
// документов в ms_system_document_link.
//
// Строка outbox пишется в той же транзакции, что и документ. Фоновый relay
// забирает её через UPDATE ... FOR UPDATE SKIP LOCKED (claim/lease), отправляет
// в link-сервис и удаляет строку при успехе. Доставка at-least-once, link-сервис
// идемпотентен.
//
// Временные ошибки ретраятся с backoff до 12 часов от первой неудачи.
// Постоянные ошибки (400/413/415/422) сразу уходят в DLQ. Ошибки хранятся
// 30 дней для разбора и повторной отправки через /internal/outbox/retry.
package linkoutbox

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	batchSize   = 100
	claimTTL    = 2 * time.Minute
	retryWindow = 12 * time.Hour
	failedTTL   = 30 * 24 * time.Hour
	httpTimeout = 5 * time.Second
)

type Event struct {
	ID             int64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ParentEndpoint string     `gorm:"column:parent_endpoint;not null" json:"parent_endpoint"`
	ParentID       int64      `gorm:"column:parent_id;not null" json:"parent_id"`
	ChildEndpoint  string     `gorm:"column:child_endpoint;not null" json:"child_endpoint"`
	ChildID        int64      `gorm:"column:child_id;not null" json:"child_id"`
	IdUser         int64      `gorm:"column:id_user" json:"id_user"`
	Attempts       int        `gorm:"column:attempts;not null;default:0" json:"attempts"`
	NextAttemptAt  time.Time  `gorm:"column:next_attempt_at;not null" json:"next_attempt_at"`
	ClaimedAt      *time.Time `gorm:"column:claimed_at" json:"claimed_at"`
	FirstFailedAt  *time.Time `gorm:"column:first_failed_at" json:"first_failed_at"`
	Retryable      bool       `gorm:"column:retryable;not null;default:true" json:"retryable"`
	SentAt         *time.Time `gorm:"column:sent_at" json:"sent_at,omitempty"` // legacy: успешные строки удаляются
	FailedAt       *time.Time `gorm:"column:failed_at" json:"failed_at"`
	LastError      string     `gorm:"column:last_error" json:"last_error"`
	CreatedAt      time.Time  `gorm:"column:created_at" json:"created_at"`
}

func (Event) TableName() string {
	return "document_link_outbox"
}

// BasisCarrier реализуют документы/отчёты, у которых есть пара основания.
type BasisCarrier interface {
	Basis() (int64, string)
}

type IDCarrier interface {
	GetID() int64
}

func Ensure(db *gorm.DB) error {
	if err := db.AutoMigrate(&Event{}); err != nil {
		return err
	}
	// Успешные события больше не храним: старые sent-строки удаляем.
	if err := db.Exec(`DELETE FROM document_link_outbox WHERE sent_at IS NOT NULL`).Error; err != nil {
		return err
	}
	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_document_link_outbox_pending
		   ON document_link_outbox (next_attempt_at, id)
		   WHERE sent_at IS NULL AND failed_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_document_link_outbox_created
		   ON document_link_outbox (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_document_link_outbox_failed
		   ON document_link_outbox (failed_at)
		   WHERE failed_at IS NOT NULL`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			return err
		}
	}
	return nil
}

// Enqueue пишет событие в локальную outbox-таблицу в переданной транзакции.
func Enqueue(
	tx *gorm.DB,
	parentEndpoint string,
	parentID int64,
	childEndpoint string,
	childID int64,
	idUser int64,
) error {
	if parentEndpoint == "" || parentID <= 0 || childEndpoint == "" || childID <= 0 {
		// Неполную четвёрку не сохраняем, но и не молчим: это могло бы
		// означать потерянную связь. Корневой документ сюда не попадает —
		// контроллер вообще не вызывает Enqueue без основания.
		log.Printf("[linkoutbox] enqueue skipped: incomplete link parent=%q/%d child=%q/%d",
			parentEndpoint, parentID, childEndpoint, childID)
		return nil
	}
	event := Event{
		ParentEndpoint: parentEndpoint,
		ParentID:       parentID,
		ChildEndpoint:  childEndpoint,
		ChildID:        childID,
		IdUser:         idUser,
		Retryable:      true,
		NextAttemptAt:  time.Now(),
		CreatedAt:      time.Now(),
	}
	return tx.Create(&event).Error
}

// RequeueFailed сбрасывает failed-события в pending. onlyRetryable=true
// не трогает постоянные ошибки (retryable=false).
func RequeueFailed(db *gorm.DB, onlyRetryable bool) (int64, error) {
	query := `
		UPDATE document_link_outbox
		SET failed_at = NULL,
		    first_failed_at = NULL,
		    retryable = TRUE,
		    attempts = 0,
		    next_attempt_at = now(),
		    claimed_at = NULL,
		    last_error = ''
		WHERE failed_at IS NOT NULL`
	if onlyRetryable {
		query += ` AND retryable = TRUE`
	}
	query += ` RETURNING id`

	var rows []struct {
		ID int64 `gorm:"column:id"`
	}
	if err := db.Raw(query).Scan(&rows).Error; err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}

// RetryHandler — внутренний endpoint сервиса: POST /internal/outbox/retry.
func RetryHandler(db *gorm.DB, token string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		got := strings.TrimSpace(r.Header.Get("X-Internal-Token"))
		if token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		requeued, err := RequeueFailed(db, true)
		if err != nil {
			log.Printf("[linkoutbox] retry handler: %v", err)
			http.Error(w, "Failed to requeue", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int64{"requeued": requeued})
	}
}

func Run(ctx context.Context, db *gorm.DB, linkURL string) {
	linkURL = strings.TrimRight(strings.TrimSpace(linkURL), "/")
	if linkURL == "" {
		return
	}
	// Сервис мог стартовать раньше link: переигрываем накопленные ошибки.
	if n, err := RequeueFailed(db, true); err != nil {
		log.Printf("[linkoutbox] startup requeue: %v", err)
	} else if n > 0 {
		log.Printf("[linkoutbox] startup requeued: %d", n)
	}

	client := &http.Client{Timeout: httpTimeout}
	ticker := time.NewTicker(time.Second)
	cleanup := time.NewTicker(time.Hour)
	defer ticker.Stop()
	defer cleanup.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := safeRunOnce(db, client, linkURL); err != nil {
				log.Printf("[linkoutbox] relay: %v", err)
			}
		case <-cleanup.C:
			if err := cleanupFailed(db); err != nil {
				log.Printf("[linkoutbox] cleanup: %v", err)
			}
		}
	}
}

func safeRunOnce(db *gorm.DB, client *http.Client, linkURL string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return runOnce(db, client, linkURL)
}

func runOnce(db *gorm.DB, client *http.Client, linkURL string) error {
	events, err := claimBatch(db)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}

	sent := 0
	failed := 0
	for _, event := range events {
		if err := sendEvent(client, linkURL, event); err != nil {
			failed++
			if markErr := markFailed(db, event, err); markErr != nil {
				log.Printf("[linkoutbox] mark failed id=%d: %v", event.ID, markErr)
			}
			continue
		}
		sent++
		if err := deleteEvent(db, event.ID); err != nil {
			log.Printf("[linkoutbox] delete sent id=%d: %v", event.ID, err)
		}
	}
	if sent > 0 || failed > 0 {
		log.Printf("[linkoutbox] batch: sent=%d failed=%d", sent, failed)
	}
	return nil
}

func claimBatch(db *gorm.DB) ([]Event, error) {
	var events []Event
	err := db.Raw(`
		UPDATE document_link_outbox
		SET claimed_at = now(), attempts = attempts + 1
		WHERE id IN (
			SELECT id
			FROM document_link_outbox
			WHERE sent_at IS NULL
			  AND failed_at IS NULL
			  AND next_attempt_at <= now()
			  AND (claimed_at IS NULL OR claimed_at < now() - make_interval(secs => ?))
			ORDER BY id
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, parent_endpoint, parent_id, child_endpoint, child_id,
		          id_user, attempts, first_failed_at, retryable
	`, claimTTL.Seconds(), batchSize).Scan(&events).Error
	return events, err
}

type deliveryError struct {
	status    int
	message   string
	retryable bool
}

func (e *deliveryError) Error() string {
	if e.status != 0 {
		return fmt.Sprintf("link service status %d: %s", e.status, e.message)
	}
	return e.message
}

func isPermanentStatus(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge,
		http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

func sendEvent(client *http.Client, linkURL string, event Event) error {
	body, err := json.Marshal(map[string]any{
		"parent_endpoint": event.ParentEndpoint,
		"parent_id":       event.ParentID,
		"child_endpoint":  event.ChildEndpoint,
		"child_id":        event.ChildID,
		"id_user":         event.IdUser,
	})
	if err != nil {
		return &deliveryError{message: err.Error(), retryable: false}
	}
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, linkURL+"/api/document_link", bytes.NewReader(body))
	if err != nil {
		return &deliveryError{message: err.Error(), retryable: false}
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return &deliveryError{message: err.Error(), retryable: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return &deliveryError{
			status:    resp.StatusCode,
			message:   strings.TrimSpace(string(msg)),
			retryable: !isPermanentStatus(resp.StatusCode),
		}
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

func deleteEvent(db *gorm.DB, id int64) error {
	return db.Exec(`DELETE FROM document_link_outbox WHERE id = ?`, id).Error
}

// failureOutcome — чистое решение о судьбе события после неудачной доставки.
// Расчёт задержки (backoff с jitter) оставлен в markFailed: он недетерминирован
// и не нужен для проверки самого решения.
type failureOutcome struct {
	Retryable      bool
	IntoDLQ        bool
	SetFirstFailed bool
}

func decideFailure(event Event, sendErr error, now time.Time) failureOutcome {
	retryable := true
	var de *deliveryError
	if errors.As(sendErr, &de) {
		retryable = de.retryable
	}
	out := failureOutcome{
		Retryable:      retryable,
		SetFirstFailed: event.FirstFailedAt == nil,
	}
	if !retryable {
		out.IntoDLQ = true
		return out
	}
	first := event.FirstFailedAt
	if first == nil {
		first = &now
	}
	if now.Sub(*first) >= retryWindow {
		out.IntoDLQ = true
	}
	return out
}

func markFailed(db *gorm.DB, event Event, sendErr error) error {
	now := time.Now()
	out := decideFailure(event, sendErr, now)
	updates := map[string]any{
		"claimed_at": nil,
		"last_error": truncate(sendErr.Error(), 2000),
		"retryable":  out.Retryable,
	}
	if out.SetFirstFailed {
		updates["first_failed_at"] = now
	}
	if out.IntoDLQ {
		updates["failed_at"] = now
	} else {
		updates["next_attempt_at"] = now.Add(backoff(event.Attempts))
	}
	return db.Model(&Event{}).Where("id = ?", event.ID).Updates(updates).Error
}

func backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	if attempts > 10 {
		attempts = 10
	}
	d := time.Second << uint(attempts)
	if d > 15*time.Minute {
		d = 15 * time.Minute
	}
	// ±20% jitter, чтобы сервисы не били одновременно.
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

func cleanupFailed(db *gorm.DB) error {
	result := db.Exec(`
		DELETE FROM document_link_outbox
		WHERE id IN (
			SELECT id FROM document_link_outbox
			WHERE failed_at IS NOT NULL
			  AND failed_at < ?
			LIMIT 1000
		)
	`, time.Now().Add(-failedTTL))
	if result.Error == nil && result.RowsAffected > 0 {
		log.Printf("[linkoutbox] cleanup: removed %d failed rows", result.RowsAffected)
	}
	return result.Error
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
