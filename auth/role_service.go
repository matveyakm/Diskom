package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
)

type employeeRoleGroup struct {
	ID     int64
	RoleID int64
	Name   string
}

func (a *App) employeeRoleGroups(ctx context.Context, employeeID int64) ([]employeeRoleGroup, error) {
	if employeeID <= 0 {
		return nil, nil
	}
	if strings.TrimSpace(a.cfg.RoleGroupLedgerURL) == "" {
		return nil, nil
	}

	entries, err := a.fetchRoleGroupLedger(ctx, employeeID)
	if err != nil {
		return nil, err
	}

	seen := make(map[int64]struct{}, len(entries))
	groups := make([]employeeRoleGroup, 0, len(entries))
	for _, entry := range entries {
		if entry.Balance <= 0 || entry.IDRoleGroup <= 0 || entry.IDRole <= 0 {
			continue
		}
		if _, ok := seen[entry.IDRoleGroup]; ok {
			continue
		}
		seen[entry.IDRoleGroup] = struct{}{}
		groups = append(groups, employeeRoleGroup{ID: entry.IDRoleGroup, RoleID: entry.IDRole})
	}
	if len(groups) == 0 {
		return groups, nil
	}

	ids := make([]int64, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, group.ID)
	}
	names, err := a.fetchRoleGroupDirectory(ctx, ids)
	if err != nil {
		log.Printf("role_group_directory lookup failed: %v", err)
	}
	for i := range groups {
		groups[i].Name = strings.TrimSpace(names[groups[i].ID])
		if groups[i].Name == "" {
			groups[i].Name = fmt.Sprintf("Ролевая группа #%d", groups[i].ID)
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Name == groups[j].Name {
			return groups[i].ID < groups[j].ID
		}
		return groups[i].Name < groups[j].Name
	})
	return groups, nil
}

func findRoleGroup(groups []employeeRoleGroup, id int64) (employeeRoleGroup, bool) {
	for _, group := range groups {
		if group.ID == id {
			return group, true
		}
	}
	return employeeRoleGroup{}, false
}
