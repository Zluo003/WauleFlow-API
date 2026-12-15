package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// SharedAssetLibraryGrant 共享素材库授权记录（支持 user 与 team）。
type SharedAssetLibraryGrant struct {
	ent.Schema
}

func (SharedAssetLibraryGrant) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "shared_asset_library_grants"},
	}
}

func (SharedAssetLibraryGrant) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (SharedAssetLibraryGrant) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("library_id"),
		field.String("grantee_type").MaxLen(16).Default("user"),
		field.Int64("grantee_user_id").Optional().Nillable(),
		field.Int64("grantee_team_id").Optional().Nillable(),
		field.String("role").MaxLen(16).Default("viewer"),
		field.String("status").MaxLen(24).Default("pending"),
		field.Int64("granted_by_user_id"),
		field.Time("responded_at").Optional().Nillable(),
		field.Time("revoked_at").Optional().Nillable(),
	}
}

func (SharedAssetLibraryGrant) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("library_id", "status"),
		index.Fields("grantee_user_id", "status"),
		index.Fields("grantee_team_id", "status"),
	}
}
