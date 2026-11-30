package linkapi

import (
	"log"
	"time"

	"ms_system_document_link/model"

	"gorm.io/gorm/clause"
)

func (a *API) findTree(root endpointID) (*model.Tree, error) {
	var tree model.Tree
	result := a.db.Where(
		"root_endpoint = ? AND root_id = ?",
		root.Endpoint, root.ID,
	).Limit(1).Find(&tree)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &tree, nil
}

func (a *API) saveTree(root endpointID, name string) (*model.Tree, error) {
	tree := model.Tree{
		RootEndpoint: root.Endpoint,
		RootID:       root.ID,
		Name:         name,
		UpdatedAt:    time.Now(),
	}
	err := a.db.Clauses(
		clause.OnConflict{
			Columns: []clause.Column{
				{Name: "root_endpoint"},
				{Name: "root_id"},
			},
			DoUpdates: clause.Assignments(map[string]any{
				"name":       name,
				"updated_at": time.Now(),
			}),
		},
		clause.Returning{},
	).Create(&tree).Error
	if err != nil {
		return nil, err
	}
	return &tree, nil
}

// rekeyTree переносит имя, поставленное «не тому» корню, на настоящий:
// ребро родителя может прийти позже ребёнка, и тогда дерево временно
// существовало с промежуточным корнем. Непустое имя настоящего корня
// приоритетнее; устаревшая строка удаляется.
func (a *API) rekeyTree(child endpointID) {
	var rows []model.Tree
	if err := a.db.Where(
		"root_endpoint = ? AND root_id = ?",
		child.Endpoint, child.ID,
	).Find(&rows).Error; err != nil || len(rows) == 0 {
		return
	}

	root, err := a.findRoot(child.Endpoint, child.ID)
	if err != nil {
		log.Printf("tree rekey: find root: %v", err)
		return
	}
	if root.Endpoint == child.Endpoint && root.ID == child.ID {
		return
	}

	for _, row := range rows {
		var existing model.Tree
		lookup := a.db.Where(
			"root_endpoint = ? AND root_id = ?",
			root.Endpoint, root.ID,
		).Limit(1).Find(&existing)
		if lookup.Error != nil {
			log.Printf("tree rekey: lookup: %v", lookup.Error)
			continue
		}

		if lookup.RowsAffected > 0 {
			if existing.Name == "" && row.Name != "" {
				if err := a.db.Model(&model.Tree{}).Where("id = ?", existing.Id).
					Updates(map[string]any{"name": row.Name, "updated_at": time.Now()}).Error; err != nil {
					log.Printf("tree rekey: update name: %v", err)
					continue
				}
			}
			if err := a.db.Where("id = ?", row.Id).Delete(&model.Tree{}).Error; err != nil {
				log.Printf("tree rekey: delete stale: %v", err)
			}
			continue
		}

		if err := a.db.Model(&model.Tree{}).Where("id = ?", row.Id).
			Updates(map[string]any{
				"root_endpoint": root.Endpoint,
				"root_id":       root.ID,
				"updated_at":    time.Now(),
			}).Error; err != nil {
			log.Printf("tree rekey: move: %v", err)
		}
	}
}

func (a *API) findRoot(endpoint string, id int64) (endpointID, error) {
	var row struct {
		ParentEndpoint string `gorm:"column:parent_endpoint"`
		ParentID       int64  `gorm:"column:parent_id"`
	}
	err := a.db.Raw(`
		WITH RECURSIVE up AS (
			SELECT parent_endpoint, parent_id, child_endpoint, child_id
			FROM document_link
			WHERE child_endpoint = ? AND child_id = ?
			UNION
			SELECT l.parent_endpoint, l.parent_id, l.child_endpoint, l.child_id
			FROM document_link l
			JOIN up u
			  ON l.child_endpoint = u.parent_endpoint
			 AND l.child_id = u.parent_id
		)
		SELECT parent_endpoint, parent_id
		FROM up
		WHERE NOT EXISTS (
			SELECT 1 FROM document_link l2
			WHERE l2.child_endpoint = up.parent_endpoint
			  AND l2.child_id = up.parent_id
		)
		LIMIT 1
	`, endpoint, id).Scan(&row).Error
	if err != nil {
		return endpointID{}, err
	}
	if row.ParentEndpoint == "" {
		return endpointID{Endpoint: endpoint, ID: id}, nil
	}
	return endpointID{Endpoint: row.ParentEndpoint, ID: row.ParentID}, nil
}

func (a *API) findDescendants(root endpointID) ([]model.Link, error) {
	edges := make([]model.Link, 0)
	err := a.db.Raw(`
		WITH RECURSIVE down AS (
			SELECT id, parent_endpoint, parent_id, child_endpoint, child_id,
			       created_at, id_user
			FROM document_link
			WHERE parent_endpoint = ? AND parent_id = ?
			UNION
			SELECT l.id, l.parent_endpoint, l.parent_id, l.child_endpoint, l.child_id,
			       l.created_at, l.id_user
			FROM document_link l
			JOIN down d
			  ON l.parent_endpoint = d.child_endpoint
			 AND l.parent_id = d.child_id
		)
		SELECT id, parent_endpoint, parent_id, child_endpoint, child_id,
		       created_at, id_user
		FROM down
	`, root.Endpoint, root.ID).Scan(&edges).Error
	return edges, err
}

func (a *API) upsert(link *model.Link) error {
	if err := normalizeLink(link); err != nil {
		return err
	}

	err := a.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "child_endpoint"},
			{Name: "child_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"parent_endpoint", "parent_id", "id_user",
		}),
	}).Create(link).Error
	if err != nil {
		return err
	}

	// Если у ребёнка уже было имя (поставили до доставки этого ребра),
	// переносим его на настоящий корень. На обычном пути это дешёвый
	// промах по индексу: строки дерева для ребёнка нет.
	a.rekeyTree(endpointID{Endpoint: link.ChildEndpoint, ID: link.ChildID})
	return nil
}
