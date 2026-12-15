package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SharedAssetLibraryChange 共享素材库单调 revision 增量变更日志。
type SharedAssetLibraryChange struct {
	ent.Schema
}

func (SharedAssetLibraryChange) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "shared_asset_library_changes"},
	}
}

func (SharedAssetLibraryChange) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("library_id"),
		field.Int64("revision"),
		field.Int64("item_id"),
		field.String("action").MaxLen(16).NotEmpty(),
		field.JSON("snapshot_json", map[string]any{}).Optional(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (SharedAssetLibraryChange) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("library_id", "revision").Unique(),
	}
}
