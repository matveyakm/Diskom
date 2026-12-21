package sagaapi

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	// sagaRetentionEnv — настройка срока хранения успешно завершённых саг.
	sagaRetentionEnv = "SAGA_RETENTION_HOURS"
	// defaultSagaRetentionHours — короткое окно для ответа на POST/повтора;
	// running и failed не удаляются автоматически никогда.
	defaultSagaRetentionHours = 1
	cleanupInterval           = 10 * time.Minute
	cleanupBatch              = 1000
)

// sagaRetention читает срок хранения completed/compensated-саг из env.
// По умолчанию 1 час; кривое или неположительное значение — громкая ошибка.
func sagaRetention() (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(sagaRetentionEnv))
	if raw == "" {
		return time.Duration(defaultSagaRetentionHours) * time.Hour, nil
	}
	hours, err := strconv.Atoi(raw)
	if err != nil || hours <= 0 {
		return 0, fmt.Errorf("invalid %s %q: want positive integer hours", sagaRetentionEnv, raw)
	}
	return time.Duration(hours) * time.Hour, nil
}

// StartCleanup запускает периодическую чистку журнала: completed/compensated
// саги старше retention удаляются вместе со своими шагами. Саги в running
// (их судьбу решает исполнение/recovery) и failed (нужны для разбора и ручного
// повтора отката) не удаляются никогда. Проход сразу при старте, далее раз в
// 10 минут — чтобы окно в 1 час соблюдалось с небольшим хвостом.
func (a *API) StartCleanup(retention time.Duration) {
	go func() {
		ticker := time.NewTicker(cleanupInterval)
		defer ticker.Stop()
		for {
			removed, err := cleanupOldSagas(a.db, time.Now().Add(-retention))
			if err != nil {
				log.Printf("[saga-cleanup] %v", err)
			} else if removed > 0 {
				log.Printf("[saga-cleanup] removed=%d", removed)
			}
			<-ticker.C
		}
	}()
}

// cleanupOldSagas удаляет не более cleanupBatch саг в статусах completed/
// compensated старше cutoff и их шаги в одной транзакции. running/failed не
// выбираются. SKIP LOCKED — чтобы не блокировать параллельные запросы.
func cleanupOldSagas(db *gorm.DB, cutoff time.Time) (int64, error) {
	tx := db.Begin()
	if tx.Error != nil {
		return 0, tx.Error
	}
	var rows []struct {
		SagaID string `gorm:"column:saga_id"`
	}
	if err := tx.Raw(`
		SELECT saga_id FROM saga
		WHERE status IN (?, ?) AND updated_at < ?
		ORDER BY updated_at
		LIMIT ?
		FOR UPDATE SKIP LOCKED`, statusCompleted, statusCompensated, cutoff, cleanupBatch).Scan(&rows).Error; err != nil {
		tx.Rollback()
		return 0, err
	}
	if len(rows) == 0 {
		tx.Rollback()
		return 0, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.SagaID)
	}
	if err := tx.Exec(`DELETE FROM saga_step WHERE saga_id IN ?`, ids).Error; err != nil {
		tx.Rollback()
		return 0, err
	}
	res := tx.Exec(`DELETE FROM saga WHERE saga_id IN ?`, ids)
	if res.Error != nil {
		tx.Rollback()
		return 0, res.Error
	}
	if err := tx.Commit().Error; err != nil {
		return 0, err
	}
	return res.RowsAffected, nil
}
