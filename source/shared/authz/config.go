package authz

import "time"

type Config struct {
	Enabled                  bool
	TableName                string
	SystemObjectID           int64
	EmployeeDirectoryURL     string
	RoleGroupLedgerURL       string
	RolePrivilegeLedgerURL   string
	SystemObjectDirectoryURL string
	CacheTTL                 time.Duration
	RequestTimeout           time.Duration
	AdminEmployeeIDs         map[int64]struct{}
}
