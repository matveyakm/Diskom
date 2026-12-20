package main

type User struct {
	ID            string `json:"id"`
	VKID          string `json:"vk_id,omitempty"`
	Name          string `json:"name"`
	Email         string `json:"email,omitempty"`
	Avatar        string `json:"avatar,omitempty"`
	EmployeeID    int64  `json:"employee_id,omitempty"`
	Job           string `json:"job,omitempty"`
	RoleGroupID   int64  `json:"role_group_id,omitempty"`
	RoleID        int64  `json:"role_id,omitempty"`
	RoleGroupName string `json:"role_group_name,omitempty"`
}
