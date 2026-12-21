package model

import "time"

// Create role document
type Object struct {
	Id             int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Ddate          time.Time `gorm:"column:ddate" json:"ddate"`
	Dnumber        string    `gorm:"column:dnumber" json:"dnumber"`
	Note           string    `gorm:"column:note" json:"note"`
	IdBasis        int64     `gorm:"column:id_basis" json:"id_basis"`
	EndpointBasis  string    `gorm:"column:endpoint_basis" json:"endpoint_basis"`
	Status         int16     `gorm:"column:status" json:"status"`
	IdRole         int64     `gorm:"column:id_role" json:"id_role"`
	IsSystemObject int64     `gorm:"column:id_system_object" json:"id_system_object"`
	IdPrivilege    int64     `gorm:"column:id_privilege" json:"id_privilege"`
	Prefix         int16     `gorm:"column:prefix" json:"prefix"`
	IdUser         int64     `gorm:"column:id_user" json:"id_user"`
	TransactionId  string    `gorm:"column:id_transaction" json:"id_transaction"`
}

func (o *Object) GetID() int64 {
	return o.Id
}

// Basis returns the direct basis pair for document_link.
func (o *Object) Basis() (int64, string) {
	return o.IdBasis, o.EndpointBasis
}
