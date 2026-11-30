package model

import "time"

// DocumentLink — прямое ребро «родитель → ребёнок» между документами.
// Хранит только связи; реквизиты документов остаются в их собственных сервисах.
type Link struct {
	Id             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ParentEndpoint string    `gorm:"column:parent_endpoint;not null" json:"parent_endpoint"`
	ParentID       int64     `gorm:"column:parent_id;not null" json:"parent_id"`
	ChildEndpoint  string    `gorm:"column:child_endpoint;not null" json:"child_endpoint"`
	ChildID        int64     `gorm:"column:child_id;not null" json:"child_id"`
	CreatedAt      time.Time `gorm:"column:created_at" json:"created_at"`
	IdUser         int64     `gorm:"column:id_user" json:"id_user"`
}

func (Link) TableName() string {
	return "document_link"
}

// Tree — паспорт дерева: стабильный корень и пользовательское имя.
// Имена — пользовательские данные, поэтому живут отдельно от перестраиваемого
// индекса document_link: backfill пересобирает рёбра и не трогает эту таблицу.
type Tree struct {
	Id           int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	RootEndpoint string    `gorm:"column:root_endpoint;not null" json:"root_endpoint"`
	RootID       int64     `gorm:"column:root_id;not null" json:"root_id"`
	Name         string    `gorm:"column:name;not null;default:''" json:"name"`
	CreatedAt    time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at" json:"updated_at"`
	IdUser       int64     `gorm:"column:id_user" json:"id_user"`
}

func (Tree) TableName() string {
	return "document_tree"
}
