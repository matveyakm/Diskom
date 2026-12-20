package model

import "time"

// Create role document
type Object struct {
	Id             int64     `gorm:"column:id;primaryKey" json:"id"`
	Ddate          time.Time `gorm:"column:ddate" json:"ddate"`
	Dnumber        string    `gorm:"column:dnumber" json:"dnumber"`
	Note           string    `gorm:"column:note" json:"note"`
	IdBasis        int16     `gorm:"column:id_basis" json:"id_basis"`
	Status         int16     `gorm:"column:status" json:"status"`
	IdRole         int64     `gorm:"column:id_role" json:"id_role"`
	IsSystemObject int64     `gorm:"column:id_system_object" json:"id_system_object"`
	IdPrivilege    int64     `gorm:"column:id_privilege" json:"id_privilege"`
	Prefix         int16     `gorm:"column:prefix" json:"prefix"`
	IdUser         int64     `gorm:"column:id_user" json:"id_user"`
	TransactionId  string    `gorm:"column:id_transaction" json:"transaction_id"`
}

func (o *Object) GetID() int64 {
	return o.Id
}
