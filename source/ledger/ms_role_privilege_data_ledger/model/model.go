package model

import "time"

// Role data ledger
type Object struct {
	Id             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Balance        int64     `gorm:"column:balance" json:"balance"`
	IdDocument     int64     `gorm:"column:id_document" json:"id_document"`
	DDate          time.Time `gorm:"column:ddate" json:"ddate"`
	Prefix         int16     `gorm:"column:prefix" json:"prefix"`
	IdRole         int64     `gorm:"column:id_role" json:"id_role"`
	IsSystemObject int64     `gorm:"column:id_system_object" json:"id_system_object"`
	IdPrivilege    int64     `gorm:"column:id_privilege" json:"id_privilege"`
	IdTransaction  string    `gorm:"column:id_transaction" json:"id_transaction"`
}

func (o *Object) GetID() int64 {
	return o.Id
}
