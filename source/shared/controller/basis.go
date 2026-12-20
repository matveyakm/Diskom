package restController

import (
	"fmt"
	"strings"
)

// validateBasisPair проверяет согласованность пары основания документа:
// либо заполнены оба поля, либо оба пусты (документ-корень).
// «Половинчатая» пара означала бы, что ребро никогда не попадёт в outbox
// и дерево останется без связи, поэтому такой документ создавать нельзя.
func validateBasisPair(id int64, endpoint string) error {
	hasID := id > 0
	hasEndpoint := strings.TrimSpace(endpoint) != ""
	if hasID != hasEndpoint {
		return fmt.Errorf("id_basis and endpoint_basis must be both set or both empty")
	}
	return nil
}
