package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// SharedAssetLibrary 本机优先共享素材库元数据实体。
type SharedAssetLibrary struct {
	ent.Schema
}

func (SharedAssetLibrary) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "shared_asset_libraries"},
	}
}

func (SharedAssetLibrary) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (SharedAssetLibrary) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("owner_user_id"),
		field.String("name").MaxLen(128).NotEmpty(),
		field.String("description").MaxLen(500).Default(""),
		field.Int64("latest_revision").Default(0),
		field.Int64("grant_version").Default(1),
		field.String("status").MaxLen(24).Default("active"),
	}
}

func (SharedAssetLibrary) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_user_id"),
	}
}
