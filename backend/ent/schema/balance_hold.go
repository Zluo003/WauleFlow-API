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

// BalanceHold 通用三段式预冻结台账实体。
type BalanceHold struct {
	ent.Schema
}

func (BalanceHold) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "balance_holds"},
	}
}

func (BalanceHold) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (BalanceHold) Fields() []ent.Field {
	return []ent.Field{
		field.String("hold_id").MaxLen(64).NotEmpty().Unique(),
		field.Int64("user_id"),
		field.String("ledger_scope").MaxLen(16).Default("personal"),
		field.Int64("team_id").Optional().Nillable(),
		field.Int64("team_member_id").Optional().Nillable(),
		field.Int64("owner_user_id").Optional().Nillable(),
		field.String("biz_type").MaxLen(32).NotEmpty(),
		field.String("biz_id").MaxLen(64).Default(""),
		field.String("idempotency_key").MaxLen(128).NotEmpty(),
		field.Float("hold_amount").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.Float("settled_amount").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.String("status").MaxLen(16).Default("active"),
		field.Time("expires_at"),
		field.Time("settled_at").Optional().Nillable(),
		field.Time("released_at").Optional().Nillable(),
		field.JSON("metadata", map[string]any{}).Optional(),
	}
}

func (BalanceHold) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "idempotency_key").Unique(),
		index.Fields("status", "expires_at"),
		index.Fields("team_member_id"),
	}
}
