package model

import "time"

// Role data ledger
type Object struct {
	Id            int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Balance       int64     `gorm:"column:balance" json:"balance"`
	IdDocument    int64     `gorm:"column:id_document" json:"id_document"`
	DDate         time.Time `gorm:"column:ddate" json:"ddate"`
	Prefix        int16     `gorm:"column:prefix" json:"prefix"`
	Name          string    `gorm:"column:name" json:"name"`
	IdRoleGroup   int64     `gorm:"column:id_role_group" json:"id_role_group"`
	IdRole        int64     `gorm:"column:id_role" json:"id_role"`
	IdEmployee    int64     `gorm:"column:id_employee" json:"id_employee"`
	IdTransaction string    `gorm:"column:id_transaction" json:"id_transaction"`
}

func (o *Object) GetID() int64 {
	return o.Id
}
