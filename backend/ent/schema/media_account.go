package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// MediaAccount 多模态上游供应商账号池实体（当前主要用于视频模型聚合调度）。
type MediaAccount struct {
	ent.Schema
}

func (MediaAccount) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "media_accounts"},
	}
}

func (MediaAccount) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (MediaAccount) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(128).NotEmpty(),
		field.String("modality").MaxLen(24).Default("video"),
		field.String("adapter_type").MaxLen(64).NotEmpty(),
		field.String("base_url").MaxLen(512).Default(""),
		field.String("api_key_encrypted").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.String("api_key_masked").MaxLen(64).Default(""),
		field.JSON("supported_models", []map[string]any{}).Optional(),
		field.Int("concurrency_limit").Default(5),
		field.Int("priority").Default(50),
		field.Int("weight").Default(100),
		field.Float("rate_multiplier").
			SchemaType(map[string]string{dialect.Postgres: "numeric(10,4)"}).
			Default(1.0),
		field.JSON("pricing_override", map[string]any{}).Optional(),
		field.String("status").MaxLen(24).Default("active"),
		field.Bool("schedulable").Default(true),
		field.Time("temp_unschedulable_until").Optional().Nillable(),
		field.String("temp_unschedulable_reason").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Time("last_used_at").Optional().Nillable(),
		field.String("last_error").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.String("notes").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.JSON("extra", map[string]any{}).Optional(),
	}
}

func (MediaAccount) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("modality", "status", "schedulable"),
		index.Fields("adapter_type"),
		index.Fields("modality", "priority"),
	}
}
