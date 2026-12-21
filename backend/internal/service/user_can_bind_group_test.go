package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUserCanBindGroup(t *testing.T) {
	const (
		publicGroupA    int64 = 10
		publicGroupB    int64 = 11
		exclusiveGroupA int64 = 20
	)

	for _, tc := range []struct {
		name        string
		user        User
		groupID     int64
		isExclusive bool
		want        bool
	}{
		{
			name:    "public group is bindable by default",
			user:    User{},
			groupID: publicGroupA,
			want:    true,
		},
		{
			name:        "exclusive group needs an explicit grant",
			user:        User{},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        false,
		},
		{
			name:        "granted exclusive group is bindable",
			user:        User{AllowedGroups: []int64{exclusiveGroupA}},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        true,
		},
		{
			name:    "an unrestricted user keeps every public group even with a grant list",
			user:    User{AllowedGroups: []int64{exclusiveGroupA}},
			groupID: publicGroupA,
			want:    true,
		},
		{
			name:    "a restricted user keeps the public groups listed for them",
			user:    User{RestrictPublicGroups: true, AllowedGroups: []int64{publicGroupA}},
			groupID: publicGroupA,
			want:    true,
		},
		{
			name:    "a restricted user loses the public groups not listed for them",
			user:    User{RestrictPublicGroups: true, AllowedGroups: []int64{publicGroupA}},
			groupID: publicGroupB,
			want:    false,
		},
		{
			name:    "a restricted user with no list keeps no public group",
			user:    User{RestrictPublicGroups: true},
			groupID: publicGroupA,
			want:    false,
		},
		{
			name:        "restricting public groups does not widen exclusive access",
			user:        User{RestrictPublicGroups: true, AllowedGroups: []int64{publicGroupA}},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        false,
		},
		{
			name:        "a restricted user can still hold both kinds of grant",
			user:        User{RestrictPublicGroups: true, AllowedGroups: []int64{publicGroupA, exclusiveGroupA}},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        true,
		},
		{
			name:        "admin can bind exclusive group without explicit grant",
			user:        User{Role: RoleAdmin},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        true,
		},
		{
			name:        "admin can bind public and exclusive groups even if RestrictPublicGroups is set",
			user:        User{Role: RoleAdmin, RestrictPublicGroups: true},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        true,
		},
		{
			name:        "normal user role still blocked from exclusive group without grant",
			user:        User{Role: RoleUser},
			groupID:     exclusiveGroupA,
			isExclusive: true,
			want:        false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := tc.user
			require.Equal(t, tc.want, user.CanBindGroup(tc.groupID, tc.isExclusive))
		})
	}

	t.Run("nil user cannot bind any group", func(t *testing.T) {
		var nilUser *User
		require.False(t, nilUser.CanBindGroup(publicGroupA, false))
		require.False(t, nilUser.CanBindGroup(exclusiveGroupA, true))
	})
}

type stubResolveAppGroupRepo struct {
	GroupRepository
	groups []Group
}

func (r *stubResolveAppGroupRepo) ListActive(context.Context) ([]Group, error) {
	return r.groups, nil
}

func TestResolveAppManagedGroup_AdminStillPrefersYingzoOverExclusiveMidjourney(t *testing.T) {
	svc := &APIKeyService{
		groupRepo: &stubResolveAppGroupRepo{
			groups: []Group{
				{
					ID:          100,
					Name:        "mj-exclusive",
					Platform:    PlatformMidjourney,
					Status:      StatusActive,
					IsExclusive: true,
				},
				{
					ID:       200,
					Name:     DefaultYingzoGroupName,
					Platform: PlatformComposite,
					Status:   StatusActive,
				},
			},
		},
	}

	admin := &User{ID: 1, Role: RoleAdmin, Status: StatusActive}
	groupID, group := svc.resolveAppManagedGroup(context.Background(), admin, nil)
	require.NotNil(t, groupID)
	require.NotNil(t, group)
	require.Equal(t, int64(200), *groupID)
	require.Equal(t, DefaultYingzoGroupName, group.Name)
}
