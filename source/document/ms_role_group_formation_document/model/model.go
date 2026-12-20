package model

import "time"

// Create role document
type Object struct {
	Id            int64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Ddate         time.Time `gorm:"column:ddate" json:"ddate"`
	Dnumber       string    `gorm:"column:dnumber" json:"dnumber"`
	Note          string    `gorm:"column:note" json:"note"`
	IdBasis       int64     `gorm:"column:id_basis" json:"id_basis"`
	EndpointBasis string    `gorm:"column:endpoint_basis" json:"endpoint_basis"`
	Status        int16     `gorm:"column:status" json:"status"`
	IdRoleGroup   int64     `gorm:"column:id_role_group" json:"id_role_group"`
	IdRole        int64     `gorm:"column:id_role" json:"id_role"`
	IdEmployee    int64     `gorm:"column:id_employee" json:"id_employee"`
	Prefix        int16     `gorm:"column:prefix" json:"prefix"`
	IdUser        int64     `gorm:"column:id_user" json:"id_user"`
	TransactionId string    `gorm:"column:id_transaction" json:"transaction_id"`
}

func (o *Object) GetID() int64 {
	return o.Id
}

// Basis returns the direct basis pair for document_link.
func (o *Object) Basis() (int64, string) {
	return o.IdBasis, o.EndpointBasis
}
