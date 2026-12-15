package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// SharedAssetItem 共享素材库条目元数据（源文件永留本机，仅存摘要与缩略图 Key）。
type SharedAssetItem struct {
	ent.Schema
}

func (SharedAssetItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "shared_asset_items"},
	}
}

func (SharedAssetItem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (SharedAssetItem) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("library_id"),
		field.String("rel_path").MaxLen(512).NotEmpty(),
		field.String("filename").MaxLen(255).NotEmpty(),
		field.String("mime_type").MaxLen(128).Default("application/octet-stream"),
		field.Int64("size_bytes").Default(0),
		field.String("sha256").MaxLen(64).NotEmpty(),
		field.String("head_tail_hash").MaxLen(64).Default(""),
		field.String("thumb_object_key").MaxLen(512).Default(""),
		field.String("relay_object_key").MaxLen(512).Default(""),
		field.Time("relay_expires_at").Optional().Nillable(),
		field.String("source_device_id").MaxLen(128).Default(""),
		field.JSON("metadata_json", map[string]any{}).Optional(),
		field.Bool("deleted").Default(false),
		field.Int64("revision").Default(1),
		field.Int64("created_by_user_id"),
	}
}

func (SharedAssetItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("library_id", "revision"),
		index.Fields("library_id", "sha256"),
	}
}
