package auth

import (
	"errors"
	"testing"
)

// TestAllowed проверяет ожидаемую матрицу прав независимо от таблицы в коде.
func TestAllowed(t *testing.T) {
	tests := []struct {
		// role — проверяемая роль учётной записи.
		role string
		// perm — проверяемое полномочие.
		perm Perm
		// want — ожидаемое решение о доступе.
		want bool
	}{
		{RoleAdmin, PermSelfManage, true},
		{RoleEditor, PermSelfManage, true},
		{RoleViewer, PermSelfManage, true},
		{RoleAdmin, PermUsersManage, true},
		{RoleEditor, PermUsersManage, false},
		{RoleViewer, PermUsersManage, false},
		{RoleAdmin, PermGroupsRead, true},
		{RoleEditor, PermGroupsRead, true},
		{RoleViewer, PermGroupsRead, false},
		{RoleAdmin, PermReportsRead, true},
		{RoleEditor, PermReportsRead, true},
		{RoleViewer, PermReportsRead, true},
		{RoleAdmin, PermReportsManage, true},
		{RoleEditor, PermReportsManage, false},
		{RoleViewer, PermReportsManage, false},
		{RoleAdmin, PermScriptsRead, true},
		{RoleEditor, PermScriptsRead, true},
		{RoleViewer, PermScriptsRead, false},
		{RoleAdmin, PermScriptsManage, true},
		{RoleEditor, PermScriptsManage, false},
		{RoleViewer, PermScriptsManage, false},
		{"root", PermSelfManage, false}, // неизвестная роль
		{RoleAdmin, "unknown", false},   // неизвестное право
		{"", PermSelfManage, false},
		{RoleAdmin, "", false},
	}

	for _, tt := range tests {
		if got := Allowed(tt.role, tt.perm); got != tt.want {
			t.Errorf(
				"Allowed(%q, %q) = %v, want %v",
				tt.role,
				tt.perm,
				got,
				tt.want,
			)
		}
	}
}

// TestKnown проверяет распознавание известных разрешений.
func TestKnown(t *testing.T) {
	tests := []struct {
		// perm — проверяемое полномочие.
		perm Perm
		// want — должно ли полномочие входить в известный набор.
		want bool
	}{
		{PermSelfManage, true},
		{PermUsersManage, true},
		{PermGroupsRead, true},
		{PermReportsRead, true},
		{PermManageDelivery, true}, // полномочие
		{PermPublishReports, true}, // полномочие
		{"unknown", false},         // не объявлено в матрице
		{"", false},
	}

	for _, tt := range tests {
		if got := Known(tt.perm); got != tt.want {
			t.Errorf("Known(%q) = %v, want %v", tt.perm, got, tt.want)
		}
	}
}

// ValidatePermissions: полномочия назначаются только editor, значения —
// из фиксированного набора, без дубликатов; ошибка — 422 validation_failed
// по полю permissions.
func TestValidatePermissions(t *testing.T) {
	tests := []struct {
		// name — проверяемый набор полномочий.
		name string
		// role — роль учётной записи.
		role string
		// perms — полномочия для проверки.
		perms []string
		// want — ожидаемый код ошибки поля; пустая строка означает успех.
		want string
	}{
		{"empty admin", RoleAdmin, nil, ""},
		{"empty viewer", RoleViewer, []string{}, ""},
		{
			"editor both", RoleEditor,
			[]string{"manage_delivery", "publish_reports"},
			"",
		},
		{"editor one", RoleEditor, []string{"publish_reports"}, ""},
		{
			"duplicate", RoleEditor,
			[]string{"publish_reports", "publish_reports"},
			"duplicate",
		},
		{"unknown", RoleEditor, []string{"reports.read"}, "unknown"},
		{
			"matrix perm is not a capability", RoleEditor,
			[]string{"self.manage"},
			"unknown",
		},
		{"viewer non-empty", RoleViewer, []string{"publish_reports"}, "role"},
		{"admin non-empty", RoleAdmin, []string{"publish_reports"}, "role"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePermissions(tt.role, tt.perms)

			if tt.want == "" {
				if err != nil {
					t.Fatalf(
						"ValidatePermissions(%q, %v) = %v, want nil",
						tt.role, tt.perms, err,
					)
				}

				return
			}

			if err == nil {
				t.Fatalf(
					"ValidatePermissions(%q, %v) = nil, want error",
					tt.role, tt.perms,
				)
			}

			ve := &ValidationError{}
			ok := errors.As(err, &ve)

			if !ok || ve.Field != "permissions" || ve.Code != tt.want {
				t.Fatalf("error = %#v, want permissions/%s", err, tt.want)
			}
		})
	}
}
