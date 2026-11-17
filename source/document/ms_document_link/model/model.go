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
