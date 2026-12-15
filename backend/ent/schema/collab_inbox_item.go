package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// CollabInboxItem 跨网协作投送收件箱条目。
type CollabInboxItem struct {
	ent.Schema
}

func (CollabInboxItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "collab_inbox_items"},
	}
}

func (CollabInboxItem) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (CollabInboxItem) Fields() []ent.Field {
	return []ent.Field{
		field.String("item_id").MaxLen(64).NotEmpty().Unique(),
		field.Int64("sender_user_id"),
		field.String("sender_device_id").MaxLen(128).Default(""),
		field.Int64("target_user_id"),
		field.String("target_device_id").MaxLen(128).Default(""),
		field.String("filename").MaxLen(255).NotEmpty(),
		field.String("mime_type").MaxLen(128).Default("application/octet-stream"),
		field.Int64("size_bytes").Default(0),
		field.String("sha256").MaxLen(64).Default(""),
		field.String("object_key").MaxLen(512).NotEmpty(),
		field.String("thumb_object_key").MaxLen(512).Default(""),
		field.String("note").MaxLen(500).Default(""),
		field.JSON("metadata_json", map[string]any{}).Optional(),
		field.String("status").MaxLen(24).Default("pending"),
		field.Time("acked_at").Optional().Nillable(),
		field.Time("expires_at"),
	}
}

func (CollabInboxItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("target_user_id", "status", "created_at"),
	}
}
