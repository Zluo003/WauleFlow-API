package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// TeamMember 团队成员关系及独立额度账本 schema。
type TeamMember struct {
	ent.Schema
}

func (TeamMember) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "team_members"},
	}
}

func (TeamMember) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (TeamMember) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("team_id"),
		field.Int64("user_id"),
		field.String("role").
			MaxLen(16).
			NotEmpty(),
		field.String("status").
			MaxLen(16).
			Default("active"),
		field.String("leave_reason").
			MaxLen(16).
			Optional().
			Nillable(),
		field.Float("allocated_balance").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.Float("frozen_balance").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.Time("joined_at").
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("leaving_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("left_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (TeamMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("team_id", "status"),
		index.Fields("user_id", "status"),
	}
}
