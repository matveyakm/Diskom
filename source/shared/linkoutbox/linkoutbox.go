// Package linkoutbox — transactional outbox для доставки прямых связей
// документов в ms_document_link.
//
// Строка outbox пишется в той же транзакции, что и документ. Фоновый relay
// забирает её через UPDATE ... FOR UPDATE SKIP LOCKED (claim/lease), отправляет
// в link-сервис и отмечает sent_at. Доставка at-least-once, link-сервис
// идемпотентен. Ошибки ретраятся с backoff; после maxAttempts строка уходит
// в DLQ (failed_at) и больше не выбирается. Отправленные строки чистятся по TTL.
package linkoutbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	maxAttempts = 10
	batchSize   = 100
	claimTTL    = 2 * time.Minute
	sentTTL     = 7 * 24 * time.Hour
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
	SentAt         *time.Time `gorm:"column:sent_at" json:"sent_at"`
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
	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_document_link_outbox_pending
		   ON document_link_outbox (next_attempt_at, id)
		   WHERE sent_at IS NULL AND failed_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_document_link_outbox_created
		   ON document_link_outbox (created_at)`,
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
		return nil
	}
	event := Event{
		ParentEndpoint: parentEndpoint,
		ParentID:       parentID,
		ChildEndpoint:  childEndpoint,
		ChildID:        childID,
		IdUser:         idUser,
		NextAttemptAt:  time.Now(),
		CreatedAt:      time.Now(),
	}
	return tx.Create(&event).Error
}

func Run(ctx context.Context, db *gorm.DB, linkURL string) {
	linkURL = strings.TrimRight(strings.TrimSpace(linkURL), "/")
	if linkURL == "" {
		return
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
			if err := cleanupSent(db); err != nil {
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
		if err := markSent(db, event.ID); err != nil {
			log.Printf("[linkoutbox] mark sent id=%d: %v", event.ID, err)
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
			  AND (claimed_at IS NULL OR claimed_at < now() - interval '2 minutes')
			ORDER BY id
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, parent_endpoint, parent_id, child_endpoint, child_id,
		          id_user, attempts
	`, batchSize).Scan(&events).Error
	return events, err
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
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, linkURL+"/api/document_link", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("link service status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

func markSent(db *gorm.DB, id int64) error {
	now := time.Now()
	return db.Model(&Event{}).Where("id = ?", id).Updates(map[string]any{
		"sent_at":    now,
		"claimed_at": nil,
		"last_error": "",
		"failed_at":  nil,
	}).Error
}

func markFailed(db *gorm.DB, event Event, sendErr error) error {
	now := time.Now()
	updates := map[string]any{
		"claimed_at":  nil,
		"last_error":  truncate(sendErr.Error(), 2000),
	}
	if event.Attempts >= maxAttempts {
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
	if attempts > 8 {
		attempts = 8
	}
	d := time.Duration(1<<uint(attempts)) * time.Second
	if d > 5*time.Minute {
		return 5 * time.Minute
	}
	return d
}

func cleanupSent(db *gorm.DB) error {
	return db.Exec(`
		DELETE FROM document_link_outbox
		WHERE id IN (
			SELECT id FROM document_link_outbox
			WHERE sent_at IS NOT NULL
			  AND sent_at < now() - interval '7 days'
			LIMIT 1000
		)
	`).Error
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
