package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// TeamQuotaLedger 主从额度划拨与清算不可变审计台账 schema。
type TeamQuotaLedger struct {
	ent.Schema
}

func (TeamQuotaLedger) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "team_quota_ledger"},
	}
}

func (TeamQuotaLedger) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("team_id"),
		field.Int64("team_member_id"),
		field.Int64("owner_user_id"),
		field.Int64("member_user_id"),
		field.Int64("operator_user_id").
			Optional().
			Nillable(),
		field.String("action").
			MaxLen(32).
			NotEmpty(),
		field.Float("amount").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.Float("owner_balance_before").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.Float("owner_balance_after").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.Float("member_allocated_before").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.Float("member_allocated_after").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}),
		field.String("ref_hold_id").
			MaxLen(64).
			Optional().
			Nillable(),
		field.String("idempotency_key").
			MaxLen(128).
			Optional().
			Nillable(),
		field.String("note").
			MaxLen(255).
			Default(""),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (TeamQuotaLedger) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("team_id", "created_at"),
		index.Fields("team_member_id", "created_at"),
	}
}
