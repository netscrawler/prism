package auth

import (
	"slices"
	"testing"
)

// TestEffectivePermissions проверяет вычисление итоговых разрешений роли и учётной записи.
func TestEffectivePermissions(t *testing.T) {
	if got := EffectivePermissions(
		RoleAdmin,
		[]string{"junk"},
	); !slices.Equal(
		got,
		[]string{string(PermManageDelivery), string(PermPublishReports)},
	) {
		t.Fatalf("admin permissions: %v", got)
	}

	if got := EffectivePermissions(
		RoleEditor,
		nil,
	); got == nil ||
		len(got) != 0 {
		t.Fatalf("editor permissions: %#v", got)
	}
}
