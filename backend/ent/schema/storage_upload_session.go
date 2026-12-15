package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// StorageUploadSession 客户端直传阿里云 OSS 会话记录。
type StorageUploadSession struct {
	ent.Schema
}

func (StorageUploadSession) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "storage_upload_sessions"},
	}
}

func (StorageUploadSession) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (StorageUploadSession) Fields() []ent.Field {
	return []ent.Field{
		field.String("session_id").MaxLen(64).NotEmpty().Unique(),
		field.Int64("user_id"),
		field.String("purpose").MaxLen(24).NotEmpty(),
		field.String("object_key").MaxLen(512).NotEmpty(),
		field.String("filename").MaxLen(255).Default(""),
		field.String("mime_type").MaxLen(128).Default("application/octet-stream"),
		field.Int64("size_bytes"),
		field.String("sha256").MaxLen(64).NotEmpty(),
		field.String("head_tail_hash").MaxLen(64).NotEmpty(),
		field.String("upload_mode").MaxLen(16).Default("single"),
		field.String("oss_upload_id").MaxLen(256).Default(""),
		field.String("etag").MaxLen(128).Default(""),
		field.Bool("accelerated").Default(false),
		field.Bool("instant_hit").Default(false),
		field.String("status").MaxLen(16).Default("pending"),
		field.Time("expires_at"),
		field.Time("completed_at").Optional().Nillable(),
	}
}

func (StorageUploadSession) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("purpose", "sha256", "head_tail_hash", "size_bytes"),
		index.Fields("user_id", "object_key"),
	}
}
