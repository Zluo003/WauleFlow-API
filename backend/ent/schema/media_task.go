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

// MediaTask 统一多模态异步任务实体。
type MediaTask struct {
	ent.Schema
}

func (MediaTask) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "media_tasks"},
	}
}

func (MediaTask) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (MediaTask) Fields() []ent.Field {
	return []ent.Field{
		field.String("task_id").MaxLen(64).NotEmpty().Unique(),
		field.String("client_task_id").MaxLen(128).Default(""),
		field.String("idempotency_key").MaxLen(128).NotEmpty(),
		field.Int64("user_id"),
		field.Int64("api_key_id").Optional().Nillable(),
		field.String("ledger_scope").MaxLen(16).Default("personal"),
		field.Int64("team_id").Optional().Nillable(),
		field.Int64("team_member_id").Optional().Nillable(),
		field.String("modality").MaxLen(24).NotEmpty(),
		field.String("action").MaxLen(32).Default("generate"),
		field.String("model").MaxLen(128).NotEmpty(),
		field.Int64("media_account_id").Optional().Nillable(),
		field.String("adapter_type").MaxLen(64).Default(""),
		field.String("upstream_model").MaxLen(128).Default(""),
		field.String("provider_name").MaxLen(64).Default(""),
		field.String("upstream_task_id").MaxLen(128).Default(""),
		field.String("status").MaxLen(24).Default("queued"),
		field.Int("progress").Default(0),
		field.JSON("input_json", map[string]any{}).Optional(),
		field.JSON("params_json", map[string]any{}).Optional(),
		field.JSON("outputs_json", []map[string]any{}).Optional(),
		field.JSON("billing_meta", map[string]any{}).Optional(),
		field.String("hold_id").MaxLen(64).Default(""),
		field.Float("estimated_cost").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.Float("hold_amount").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.Float("actual_cost").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.String("error_code").MaxLen(64).Default(""),
		field.String("error_message").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Int("retry_count").Default(0),
		field.Time("next_poll_at").Optional().Nillable(),
		field.Time("started_at").Optional().Nillable(),
		field.Time("completed_at").Optional().Nillable(),
	}
}

func (MediaTask) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "idempotency_key").Unique(),
		index.Fields("user_id", "client_task_id"),
		index.Fields("status", "next_poll_at"),
		index.Fields("user_id", "created_at"),
		index.Fields("media_account_id", "status"),
	}
}
