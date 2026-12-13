package ldap

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCompute(t *testing.T) {
	viewer := Group{GUID: uuid.UUID{1}, DN: "CN=Renamed"}
	editor := Group{GUID: uuid.UUID{2}}
	admin := Group{GUID: uuid.UUID{3}}
	unmapped := Group{GUID: uuid.UUID{4}, DN: viewer.DN}
	firstAccessGroup := uuid.UUID{5}
	secondAccessGroup := uuid.UUID{6}
	mappings := []Mapping{
		{ADGroupGUID: admin.GUID, Kind: "role", Role: "admin"},
		{ADGroupGUID: editor.GUID, Kind: "role", Role: "editor"},
		{ADGroupGUID: viewer.GUID, Kind: "role", Role: "viewer"},
		{
			ADGroupGUID:   editor.GUID,
			Kind:          "access_group",
			AccessGroupID: secondAccessGroup,
		},
		{
			ADGroupGUID:   viewer.GUID,
			Kind:          "access_group",
			AccessGroupID: firstAccessGroup,
		},
		{
			ADGroupGUID:   editor.GUID,
			Kind:          "access_group",
			AccessGroupID: firstAccessGroup,
		},
		{
			ADGroupGUID: viewer.GUID,
			Kind:        "permission",
			Permission:  "publish_reports",
		},
		{
			ADGroupGUID: editor.GUID,
			Kind:        "permission",
			Permission:  "manage_delivery",
		},
		{
			ADGroupGUID: editor.GUID,
			Kind:        "permission",
			Permission:  "publish_reports",
		},
		{
			ADGroupGUID: unmapped.GUID,
			Kind:        "permission",
			Permission:  "publish_reports",
		},
	}

	tests := []struct {
		name   string
		groups []Group
		want   Rights
	}{
		{
			name:   "admin beats editor and viewer",
			groups: []Group{viewer, editor, admin},
			want: Rights{
				Role: "admin", HasRole: true,
				Groups: []uuid.UUID{firstAccessGroup, secondAccessGroup},
			},
		},
		{
			name:   "editor gets unique sorted groups and permissions",
			groups: []Group{viewer, editor},
			want: Rights{
				Role: "editor", HasRole: true,
				Groups:      []uuid.UUID{firstAccessGroup, secondAccessGroup},
				Permissions: []string{"manage_delivery", "publish_reports"},
			},
		},
		{
			name:   "renamed group keeps its mapping by GUID",
			groups: []Group{viewer},
			want: Rights{
				Role:    "viewer",
				HasRole: true,
				Groups:  []uuid.UUID{firstAccessGroup},
			},
		},
		{
			name:   "same DN with a different GUID and permission alone grant no role",
			groups: []Group{unmapped},
			want:   Rights{},
		},
	}

	reversed := slices.Clone(mappings)
	slices.Reverse(reversed)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, Compute(tt.groups, mappings))
			require.Equal(t, tt.want, Compute(tt.groups, reversed))
		})
	}
}
