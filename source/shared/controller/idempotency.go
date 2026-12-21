package restController

// Идемпотентное создание по ключевой колонке (конвенция saga: id_transaction).
//
// Канал включения — env IDEMPOTENCY_COLUMN (например, "id_transaction"); без
// него поведение прежнее. Если у сущности колонка есть и в запросе она
// непустая, Create в той же транзакции берёт advisory-lock по
// (таблица, колонка, ключ) и ищет уже созданную строку: нашлась — откат и
// 200 с существующей строкой вместо повторной вставки; не нашлась — обычный
// INSERT. Это закрывает повторную доставку POST (сеть/ретрай/неизвестный
// исход шага саги): дубль не создаётся, а вызывающий получает тот же id.
//
// Кривой формат env — громкий 500 на первом запросе (fail-closed на своём
// синтаксисе, как ACCUMULATE). Имён сущностей и полей в ядре нет.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"gorm.io/gorm"
)

// idempotencyEnvName is the only configuration knob of this feature.
const idempotencyEnvName = "IDEMPOTENCY_COLUMN"

// idempotencyColumn returns the operator-configured key column, "" when disabled.
// Malformed identifier is an error (loud 500 in the handler).
func idempotencyColumn() (string, error) {
	raw := strings.TrimSpace(os.Getenv(idempotencyEnvName))
	if raw == "" {
		return "", nil
	}
	if !reFilterColumn.MatchString(raw) {
		return "", fmt.Errorf("invalid %s %q: want column name", idempotencyEnvName, raw)
	}
	return raw, nil
}

// idempotencyKey extracts the non-empty string key from entity via a JSON
// round-trip (json names match DB column names in scaffolded models; the
// dnumber/accumulate paths use the same trick). Non-string, empty, blank or
// missing values mean "no key" — behaviour stays as before.
func idempotencyKey(entity any, col string) (string, bool) {
	raw, err := json.Marshal(entity)
	if err != nil {
		return "", false
	}
	var row map[string]any
	if err := json.Unmarshal(raw, &row); err != nil {
		return "", false
	}
	s, ok := row[col].(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	return s, true
}

// lockIdempotencyKey serialises concurrent creates with the same
// (table, column, key) until the end of the caller's transaction. The second
// writer waits, then finds the row created by the first one. Key is built from
// validated identifiers/values and passed as a bind parameter, not interpolated.
func lockIdempotencyKey(tx *gorm.DB, table, col, key string) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))",
		"idempotency:"+table+":"+col+":"+key).Error
}

// idempotentHit locks the key (inside tx) and reports whether a row with that
// key already exists. When found, the caller must roll back the tx (no writes
// happened) and respond 200 with existing. When the entity has no non-empty
// key, it is a no-op: (zero, false, nil).
func (r *CRUDRepository[T]) idempotentHit(tx *gorm.DB, col string, entity any) (T, bool, error) {
	var zero T
	key, ok := idempotencyKey(entity, col)
	if !ok {
		return zero, false, nil
	}
	if err := lockIdempotencyKey(tx, r.tableName, col, key); err != nil {
		return zero, false, fmt.Errorf("idempotency lock: %w", err)
	}
	var existing T
	err := tx.Table(r.tableName).Where(col+" = ?", key).Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	return existing, true, nil
}
