package ldap

import (
	"bytes"
	"slices"

	"github.com/google/uuid"
)

// Mapping связывает группу AD с одним назначением в ЛК.
type Mapping struct {
	// ADGroupGUID — неизменяемый идентификатор группы AD.
	ADGroupGUID uuid.UUID
	// Kind — вид назначения: role, access_group или permission.
	Kind string
	// Role — назначаемая роль для kind=role.
	Role string
	// AccessGroupID — идентификатор группы доступа для kind=access_group.
	AccessGroupID uuid.UUID
	// Permission — назначаемое полномочие для kind=permission.
	Permission string
}

// Rights содержит результат применения сопоставлений групп AD.
type Rights struct {
	// Role — старшая из совпавших ролей или пустая строка без роли.
	Role string
	// Groups — уникальные идентификаторы групп доступа в порядке GUID.
	Groups []uuid.UUID
	// Permissions — уникальные полномочия редактора в лексикографическом порядке.
	Permissions []string
	// HasRole показывает, назначена ли роль.
	HasRole bool
}

// Compute вычисляет права по GUID групп, сохраняя порядок результата при перестановке входных данных.
func Compute(groups []Group, mappings []Mapping) Rights {
	memberOf := make(map[uuid.UUID]struct{}, len(groups))
	for _, group := range groups {
		memberOf[group.GUID] = struct{}{}
	}

	rolePriority := map[string]int{"viewer": 1, "editor": 2, "admin": 3}

	var rights Rights

	for _, mapping := range mappings {
		if _, ok := memberOf[mapping.ADGroupGUID]; !ok {
			continue
		}

		switch mapping.Kind {
		case "role":
			if rolePriority[mapping.Role] > rolePriority[rights.Role] {
				rights.Role = mapping.Role
			}

		case "access_group":
			rights.Groups = append(rights.Groups, mapping.AccessGroupID)
		case "permission":
			rights.Permissions = append(rights.Permissions, mapping.Permission)
		}
	}

	rights.HasRole = rights.Role != ""
	slices.SortFunc(rights.Groups, func(a, b uuid.UUID) int {
		return bytes.Compare(a[:], b[:])
	})

	rights.Groups = slices.Compact(rights.Groups)

	if rights.Role == "editor" {
		slices.Sort(rights.Permissions)

		rights.Permissions = slices.Compact(rights.Permissions)
	} else {
		rights.Permissions = nil
	}

	return rights
}
