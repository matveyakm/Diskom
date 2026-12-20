package model

import "time"

// Employee position removal document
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
	IdEmployee     int64     `gorm:"column:id_employee" json:"id_employee"`
	IdOrganization int64     `gorm:"column:id_organization" json:"id_organization"`
	IdDepartment   int64     `gorm:"column:id_department" json:"id_department"`
	IdJobTitle     int64     `gorm:"column:id_job_title" json:"id_job_title"`
	Justification  string    `gorm:"column:justification" json:"justification"`
	IdUser         int64     `gorm:"column:id_user" json:"id_user"`
	TransactionId  string    `gorm:"column:id_transaction" json:"transaction_id"`
}

func (o *Object) GetID() int64 {
	return o.Id
}

// Basis returns the direct basis pair for document_link.
func (o *Object) Basis() (int64, string) {
	return o.IdBasis, o.EndpointBasis
}
